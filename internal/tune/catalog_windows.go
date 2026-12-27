package tune

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"blackbox/internal/run"
	"blackbox/internal/winreg"
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	powrprof             = syscall.NewLazyDLL("powrprof.dll")
	advapi32             = syscall.NewLazyDLL("advapi32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	systemParameters     = user32.NewProc("SystemParametersInfoW")
	activePlan           = powrprof.NewProc("PowerGetActiveScheme")
	choosePlan           = powrprof.NewProc("PowerSetActiveScheme")
	eachPlan             = powrprof.NewProc("PowerEnumerate")
	planName             = powrprof.NewProc("PowerReadFriendlyName")
	openManager          = advapi32.NewProc("OpenSCManagerW")
	openService          = advapi32.NewProc("OpenServiceW")
	configService        = advapi32.NewProc("ChangeServiceConfigW")
	controlService       = advapi32.NewProc("ControlService")
	closeService         = advapi32.NewProc("CloseServiceHandle")
	getSystemDirectory   = kernel32.NewProc("GetSystemDirectoryW")
	getWindowsDirectory  = kernel32.NewProc("GetSystemWindowsDirectoryW")
	getSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
)

const (
	getMouse, setMouse         = 0x0003, 0x0004
	getAnimation, setAnimation = 0x1042, 0x1043
	saveAndTell                = 3 // save in the profile and notify programs

	gameBar     = `Software\Microsoft\GameBar`
	gameStore   = `System\GameConfigStore`
	gameDVR     = `Software\Microsoft\Windows\CurrentVersion\GameDVR`
	graphicsKey = `SYSTEM\CurrentControlSet\Control\GraphicsDrivers`
	directX     = `Software\Microsoft\DirectX\UserGpuPreferences`
	personalize = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`
	suggestions = `Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager`
	fastStart   = `SYSTEM\CurrentControlSet\Control\Session Manager\Power`
	powerKey    = `SYSTEM\CurrentControlSet\Control\Power`
	delivery    = `SOFTWARE\Policies\Microsoft\Windows\DeliveryOptimization`
	services    = `SYSTEM\CurrentControlSet\Services\`
)

// number is one DWORD value in the registry. No value means the same as `usual`.
type number struct {
	root       syscall.Handle
	path, name string
	usual      uint32
}

func (n number) get() uint32 {
	if key, err := winreg.Open(n.root, n.path, winreg.View64); err == nil {
		defer key.Close()
		if value, ok := key.Number(n.name); ok {
			return value
		}
	}
	return n.usual
}

func (n number) exists() bool {
	key, err := winreg.Open(n.root, n.path, winreg.View64)
	if err != nil {
		return false
	}
	defer key.Close()
	_, ok := key.Number(n.name)
	return ok
}

// set removes the entry when the ordinary value is to come back. The registry is then the same as before the change.
func (n number) set(value uint32, always bool) error {
	if value == n.usual && !always {
		return winreg.DeleteValue(n.root, n.path, n.name)
	}
	return winreg.SetNumber(n.root, n.path, n.name, value)
}

// registry makes a setting out of a registry value. Several values always change together.
func registry(item Item, meaning map[string]uint32, always bool, numbers ...number) tweak {
	return tweak{Item: item, exact: true,
		read: func() (string, error) {
			now := numbers[0].get()
			for name, value := range meaning {
				if value != now {
					continue
				}
				for _, other := range numbers[1:] {
					if other.get() != value {
						return raw + strconv.Itoa(int(now)), nil // set only halfway
					}
				}
				return name, nil
			}
			return raw + strconv.Itoa(int(now)), nil
		},
		write: func(value string) error {
			wanted, known := meaning[value]
			if text, custom := strings.CutPrefix(value, raw); custom {
				parsed, err := strconv.ParseUint(text, 10, 32)
				if err != nil {
					return err
				}
				wanted, known = uint32(parsed), true
			}
			if !known {
				return errors.New("unknown value")
			}
			var failure error
			for _, number := range numbers {
				failure = errors.Join(failure, number.set(wanted, always))
			}
			return failure
		},
	}
}

var catalog = func() []tweak {
	switched := map[string]uint32{"on": 1, "off": 0}
	user, machine := winreg.User, winreg.Machine
	tweaks := []tweak{
		registry(Item{ID: "game-mode", Group: "Games", Title: "Game Mode", Effect: Small, Suggested: "on", Options: onOff("On", "Off"),
			Note: "Windows doesn't install updates and limits background work while you play. It mainly helps on weaker CPUs."},
			switched, false, number{user, gameBar, "AutoGameModeEnabled", 1}),
		registry(Item{ID: "game-capture", Group: "Games", Title: "Recording in Game Bar", Effect: Small, Options: onOff("On", "Off"),
			Note: "Lets you record games with Win+Alt+R. It really loads the GPU only when background recording is on.",
			Cost: "With it off you can't record a clip in Game Bar. Programs such as OBS or NVIDIA App still work."},
			switched, false, number{user, gameDVR, "AppCaptureEnabled", 1}, number{user, gameStore, "GameDVR_Enabled", 1}),
		mouse(),
		plans(),
		registry(Item{ID: "fast-startup", Group: "Power", Title: "Fast Startup", Effect: Steady, Admin: true, Options: onOff("On", "Off"),
			Note: "“Shut down” then doesn't fully close Windows but puts its core to sleep. Startup is a few seconds faster, but driver errors can survive a shutdown. With a Linux dual boot it's better to turn it off.",
			Cost: "With it off, startup takes a little longer."},
			switched, true, number{machine, fastStart, "HiberbootEnabled", 1}),
		hibernation(),
		registry(Item{ID: "transparency", Group: "Desktop", Title: "Transparency", Effect: Taste, Options: onOff("On", "Off"),
			Note: "The blurred background of the taskbar and menus. You see a speed difference only on a very weak GPU."},
			switched, false, number{user, personalize, "EnableTransparency", 1}),
		animations(),
		registry(Item{ID: "suggestions", Group: "Desktop", Title: "Windows ads and suggestions", Effect: Taste, Suggested: "off", Options: onOff("On", "Off"),
			Note: "Program suggestions in the Start menu, tips and suggested apps that install themselves."},
			switched, false, number{user, suggestions, "SilentInstalledAppsEnabled", 1}, number{user, suggestions, "SystemPaneSuggestionsEnabled", 1},
			number{user, suggestions, "SoftLandingEnabled", 1}, number{user, suggestions, "SubscribedContent-338388Enabled", 1}, number{user, suggestions, "SubscribedContent-338389Enabled", 1}),
		registry(Item{ID: "delivery", Group: "Background", Title: "Sending updates to other computers", Effect: Small, Admin: true, Options: onOff("As in Windows", "Off"),
			Note: "Windows Update can exchange downloaded updates with other computers. Turning it off makes sense on a slow or metered connection.",
			Cost: "Settings will say that your organization manages this option. That's normal."},
			map[string]uint32{"on": 1, "off": 0}, false, number{machine, delivery, "DODownloadMode", 1}),
	}
	if build() >= windows11 {
		tweaks = slices.Insert(tweaks, 2, windowedGames())
	}
	hags := number{machine, graphicsKey, "HwSchMode", 0}
	if hags.exists() { // the entry is made by the driver of a card that can do this
		tweaks = append(tweaks, registry(Item{ID: "hags", Group: "Games", Title: "Hardware-accelerated GPU scheduling", Effect: Small, Admin: true, Needs: "restart", Options: onOff("On", "Off"),
			Note: "The GPU arranges its own work queue. DLSS Frame Generation needs it. On older cards it usually gives nothing and sometimes causes stutters."},
			map[string]uint32{"on": 2, "off": 1}, true, hags))
	}
	for _, known := range knownServices {
		tweaks = append(tweaks, known.tweak())
	}
	return tweaks
}

const windows11 = 22000

func build() int {
	key, err := winreg.Open(winreg.Machine, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, winreg.View64)
	if err != nil {
		return 0
	}
	defer key.Close()
	number, _ := strconv.Atoi(key.Text("CurrentBuildNumber"))
	return number
}

func windowedGames() tweak {
	const name, flag = "DirectXUserGlobalSettings", "SwapEffectUpgradeEnable"
	read := func() string {
		key, err := winreg.Open(winreg.User, directX, winreg.View64)
		if err != nil {
			return ""
		}
		defer key.Close()
		return key.Text(name)
	}
	return tweak{
		Item: Item{ID: "windowed", Group: "Games", Title: "Optimizations for windowed games", Effect: Real, Suggested: "on", Options: onOff("On", "Off"),
			Note: "Older DirectX 10 and 11 games in windowed or borderless mode get a newer way of displaying frames. Lower input lag and working VRR."},
		read: func() (string, error) {
			if strings.Contains(read(), flag+"=1") {
				return "on", nil
			}
			return "off", nil
		},
		write: func(value string) error {
			// The same entry holds other graphics settings too, so only one piece changes.
			var parts []string
			for part := range strings.SplitSeq(read(), ";") {
				if part != "" && !strings.HasPrefix(part, flag+"=") {
					parts = append(parts, part)
				}
			}
			if value == "on" {
				parts = append(parts, flag+"=1")
			}
			if len(parts) == 0 {
				return winreg.DeleteValue(winreg.User, directX, name)
			}
			return winreg.SetText(winreg.User, directX, name, strings.Join(parts, ";")+";")
		},
	}
}

func parameters(action uintptr, number uintptr, data unsafe.Pointer, save uintptr) error {
	if ok, _, err := systemParameters.Call(action, number, uintptr(data), save); ok == 0 {
		return err
	}
	return nil
}

func mouse() tweak {
	return tweak{
		Item: Item{ID: "mouse", Group: "Games", Title: "Mouse acceleration", Effect: Taste, Options: onOff("On", "Off"),
			Note: "Windows calls it “Enhance pointer precision”. The faster you move, the farther the pointer goes. FPS players usually turn it off."},
		read: func() (string, error) {
			var values [3]int32
			err := parameters(getMouse, 0, unsafe.Pointer(&values), 0)
			return map[bool]string{true: "on", false: "off"}[values[2] != 0], err
		},
		write: func(value string) error {
			values := [3]int32{0, 0, 0}
			if value == "on" {
				values = [3]int32{6, 10, 1} // ordinary Windows values
			}
			return parameters(setMouse, 0, unsafe.Pointer(&values), saveAndTell)
		},
	}
}

func animations() tweak {
	return tweak{
		Item: Item{ID: "animations", Group: "Desktop", Title: "Windows animations", Effect: Taste, Options: onOff("On", "Off"),
			Note: "Without them windows and menus appear at once. The computer isn't faster, but it feels that way.",
			Cost: "It also turns off animations in Blackbox and on many websites, because they ask for the same setting."},
		read: func() (string, error) {
			var on int32
			err := parameters(getAnimation, 0, unsafe.Pointer(&on), 0)
			return map[bool]string{true: "on", false: "off"}[on != 0], err
		},
		write: func(value string) error {
			var on uintptr
			if value == "on" {
				on = 1
			}
			ok, _, err := systemParameters.Call(setAnimation, 0, on, saveAndTell)
			if ok == 0 {
				return err
			}
			return nil
		},
	}
}

func guidText(id syscall.GUID) string {
	return fmt.Sprintf("%08x-%04x-%04x-%02x%02x-%x", id.Data1, id.Data2, id.Data3, id.Data4[0], id.Data4[1], id.Data4[2:])
}

func listPlans() map[string]syscall.GUID {
	const accessScheme = 16
	found := map[string]syscall.GUID{}
	if eachPlan.Find() != nil {
		return found
	}
	for i := range 32 {
		var id syscall.GUID
		size := uint32(unsafe.Sizeof(id))
		if code, _, _ := eachPlan.Call(0, 0, 0, accessScheme, uintptr(i), uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&size))); code != 0 {
			break
		}
		found[guidText(id)] = id
	}
	return found
}

func plans() tweak {
	const saver, balanced, high = "a1841308-3541-4fab-bc81-f71556f20b4a", "381b4222-f694-41f0-9685-ff5bb260df2e", "8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c"
	item := Item{ID: "power", Group: "Power", Title: "Power plan", Effect: Real,
		Note: "On new CPUs Balanced raises the clocks when needed anyway. High performance gives a few percent at most, but also heats up on the desktop.",
		Cost: "A faster plan means more power and noise."}
	known := listPlans()
	for _, id := range []string{saver, balanced, high} {
		if guid, ok := known[id]; ok {
			item.Options = append(item.Options, Option{id, nameOf(guid)})
		}
	}
	for id, guid := range known {
		if id != saver && id != balanced && id != high {
			item.Options = append(item.Options, Option{id, nameOf(guid)})
		}
	}
	if !portable() && ActivePlan() == saver {
		item.Suggested = balanced
	}
	return tweak{Item: item,
		read: func() (string, error) {
			if plan := ActivePlan(); plan != "" {
				return plan, nil
			}
			return "", errors.New("Windows didn't report the plan")
		},
		write: SetPlan,
	}
}

// ActivePlan returns the identifier of the current power plan.
func ActivePlan() string {
	var id *syscall.GUID
	if activePlan.Find() != nil {
		return ""
	}
	if code, _, _ := activePlan.Call(0, uintptr(unsafe.Pointer(&id))); code != 0 || id == nil {
		return ""
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(id)))
	return guidText(*id)
}

// SetPlan turns on a plan, but only one that already exists in the system.
func SetPlan(plan string) error {
	id, ok := listPlans()[plan]
	if !ok {
		return errors.New("there is no such power plan")
	}
	if code, _, _ := choosePlan.Call(0, uintptr(unsafe.Pointer(&id))); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

// FastPlan is the plan for the time of a game.
func FastPlan() string { return "8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c" }

func nameOf(id syscall.GUID) string {
	var name [256]uint16
	size := uint32(2 * len(name))
	if code, _, _ := planName.Call(0, uintptr(unsafe.Pointer(&id)), 0, 0, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&size))); code != 0 {
		return guidText(id)
	}
	return syscall.UTF16ToString(name[:])
}

func portable() bool {
	power := struct {
		line, battery, percent, saver uint8
		left, full                    uint32
	}{}
	getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&power)))
	return power.battery != 128
}

func hibernation() tweak {
	state := number{winreg.Machine, powerKey, "HibernateEnabled", 0}
	note := "Saves RAM to the disk and turns the computer off completely. It needs the large hiberfil.sys file for that."
	if info, err := os.Stat(filepath.Join(windowsDrive(), "hiberfil.sys")); err == nil && info.Size() > 0 {
		note += fmt.Sprintf(" It takes about %.0f GB now, and that's how much you get back on the system disk.", float64(info.Size())/(1<<30))
	}
	item := Item{ID: "hibernation", Group: "Power", Title: "Hibernation", Effect: Real, Admin: true, Options: onOff("On", "Off"),
		Note: note, Cost: "Without it hibernation and Fast Startup don't work. Normal sleep still does. On a laptop it's better to keep it."}
	return tweak{Item: item,
		read: func() (string, error) {
			return map[bool]string{true: "on", false: "off"}[state.get() != 0], nil
		},
		write: func(value string) error {
			_, err := run.Output(filepath.Join(system32(), "powercfg.exe"), "/hibernate", value)
			return err
		},
	}
}

func windowsDrive() string {
	var path [syscall.MAX_PATH]uint16
	getWindowsDirectory.Call(uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	return filepath.VolumeName(syscall.UTF16ToString(path[:])) + `\`
}

func system32() string {
	var path [syscall.MAX_PATH]uint16
	getSystemDirectory.Call(uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	return syscall.UTF16ToString(path[:])
}

// knownService is a service that can be turned off without breaking Windows. Blackbox doesn't touch the others.
type knownService struct {
	name, title, note, cost string
	effect                  Effect
	suggested               string
}

var knownServices = []knownService{
	{"DiagTrack", "Windows telemetry", "Collects data about how the computer works and sends it to Microsoft.", "", Small, "disabled"},
	{"WSearch", "Windows Search", "Indexes files so that search in the Start menu and File Explorer is fast. On an HDD it can keep the disk very busy.", "Searching for files will be slower, and in Outlook it may not work.", Small, ""},
	{"SysMain", "SysMain (formerly Superfetch)", "Loads programs you use often ahead of time. On an SSD the difference is almost none either way. On an HDD it sometimes keeps the disk busy after startup.", "", Small, ""},
	{"Spooler", "Printing", "Needed only for printing, including to a PDF file.", "Printers and “Microsoft Print to PDF” will stop working.", Small, ""},
	{"MapsBroker", "Offline maps", "Updates maps downloaded in the Maps app.", "", Small, "disabled"},
	{"lfsvc", "Location", "Tells programs where the computer is.", "Weather and maps won't know your location.", Small, ""},
	{"WMPNetworkSvc", "Media sharing", "Shares the Windows Media Player library on the home network.", "", Small, ""},
	{"RemoteRegistry", "Remote registry", "Lets other computers on the network change the registry. Not needed at home.", "", Steady, "disabled"},
	{"RetailDemo", "Demo mode", "Meant for computers on display in shops.", "", Small, ""},
	{"Fax", "Fax", "Sends and receives faxes.", "", Small, ""},
}

var startKinds = map[uint32]string{2: "auto", 3: "manual", 4: "disabled"}

func (k knownService) tweak() tweak {
	return tweak{
		Item: Item{ID: "service-" + k.name, Group: "Services", Title: k.title, Note: k.note, Cost: k.cost, Effect: k.effect, Suggested: k.suggested, Admin: true,
			Options: []Option{{"auto", "Automatic"}, {"manual", "When needed"}, {"disabled", "Off"}}},
		read: func() (string, error) {
			key, err := winreg.Open(winreg.Machine, services+k.name, winreg.View64)
			if err != nil {
				return "", err
			}
			defer key.Close()
			start, _ := key.Number("Start")
			if kind := startKinds[start]; kind != "" {
				return kind, nil
			}
			return "", errors.New("this isn't an ordinary service")
		},
		write: func(value string) error {
			for number, kind := range startKinds {
				if kind == value {
					return configure(k.name, number)
				}
			}
			return errors.New("unknown startup type")
		},
	}
}

func configure(name string, start uint32) error {
	const connect, change, stop, disabled, controlStop = 1, 0x0002, 0x0020, 4, 1
	const keep = 0xffffffff
	manager, _, err := openManager.Call(0, 0, connect)
	if manager == 0 {
		return err
	}
	defer closeService.Call(manager)
	label, _ := syscall.UTF16PtrFromString(name)
	service, _, err := openService.Call(manager, uintptr(unsafe.Pointer(label)), change|stop)
	if service == 0 {
		return err
	}
	defer closeService.Call(service)
	if ok, _, err := configService.Call(service, keep, uintptr(start), keep, 0, 0, 0, 0, 0, 0, 0); ok == 0 {
		return err
	}
	if start == disabled {
		var status [7]uint32
		controlService.Call(service, controlStop, uintptr(unsafe.Pointer(&status))) // a stopped service doesn't have to wait for a restart
	}
	return nil
}

// firmware reads the tables in which the board describes its parts, e.g. RAM sticks.
func firmware() []byte {
	const provider = 0x52534d42 // RSMB
	table := kernel32.NewProc("GetSystemFirmwareTable")
	size, _, _ := table.Call(provider, 0, 0, 0)
	if size < 8 || size > 1<<20 {
		return nil
	}
	data := make([]byte, size)
	got, _, _ := table.Call(provider, 0, uintptr(unsafe.Pointer(&data[0])), size)
	if got < 8 || got > size {
		return nil
	}
	length := binary.LittleEndian.Uint32(data[4:])
	return data[8:min(8+int(length), int(got))]
}
