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
	saveAndTell                = 3 // zapisz w profilu i powiadom programy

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

// number to jedna wartość DWORD w rejestrze. Brak wartości znaczy tyle co `usual`.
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

// set usuwa wpis, gdy ma wrócić zwykła wartość. Rejestr zostaje wtedy taki, jak przed zmianą.
func (n number) set(value uint32, always bool) error {
	if value == n.usual && !always {
		return winreg.DeleteValue(n.root, n.path, n.name)
	}
	return winreg.SetNumber(n.root, n.path, n.name, value)
}

// registry robi ustawienie z wartości w rejestrze. Kilka wartości naraz zawsze zmienia się razem.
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
						return raw + strconv.Itoa(int(now)), nil // ustawione tylko w połowie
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
				return errors.New("nieznana wartość")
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
		registry(Item{ID: "game-mode", Group: "Gry", Title: "Game Mode", Effect: Small, Suggested: "on", Options: onOff("Włączony", "Wyłączony"),
			Note: "Windows nie instaluje aktualizacji i ogranicza pracę w tle, gdy grasz. Pomaga głównie na słabszych CPU."},
			switched, false, number{user, gameBar, "AutoGameModeEnabled", 1}),
		registry(Item{ID: "game-capture", Group: "Gry", Title: "Nagrywanie w Game Bar", Effect: Small, Options: onOff("Włączone", "Wyłączone"),
			Note: "Pozwala nagrywać gry skrótem Win+Alt+R. Naprawdę obciąża GPU dopiero wtedy, gdy masz włączone nagrywanie w tle.",
			Cost: "Po wyłączeniu nie nagrasz klipu w Game Bar. Programy takie jak OBS albo NVIDIA App działają dalej."},
			switched, false, number{user, gameDVR, "AppCaptureEnabled", 1}, number{user, gameStore, "GameDVR_Enabled", 1}),
		mouse(),
		plans(),
		registry(Item{ID: "fast-startup", Group: "Zasilanie", Title: "Fast Startup", Effect: Steady, Admin: true, Options: onOff("Włączony", "Wyłączony"),
			Note: "„Zamknij” nie zamyka wtedy Windowsa do końca, tylko usypia jego rdzeń. Start jest o kilka sekund szybszy, ale błędy sterowników potrafią przetrwać wyłączenie. Przy dual boot z Linuksem lepiej go wyłączyć.",
			Cost: "Po wyłączeniu start potrwa trochę dłużej."},
			switched, true, number{machine, fastStart, "HiberbootEnabled", 1}),
		hibernation(),
		registry(Item{ID: "transparency", Group: "Pulpit", Title: "Przezroczystość", Effect: Taste, Options: onOff("Włączona", "Wyłączona"),
			Note: "Rozmyte tło paska zadań i menu. Różnicę w szybkości widać tylko na bardzo słabym GPU."},
			switched, false, number{user, personalize, "EnableTransparency", 1}),
		animations(),
		registry(Item{ID: "suggestions", Group: "Pulpit", Title: "Reklamy i podpowiedzi Windowsa", Effect: Taste, Suggested: "off", Options: onOff("Włączone", "Wyłączone"),
			Note: "Propozycje programów w menu Start, porady i samo instalowanie sugerowanych aplikacji."},
			switched, false, number{user, suggestions, "SilentInstalledAppsEnabled", 1}, number{user, suggestions, "SystemPaneSuggestionsEnabled", 1},
			number{user, suggestions, "SoftLandingEnabled", 1}, number{user, suggestions, "SubscribedContent-338388Enabled", 1}, number{user, suggestions, "SubscribedContent-338389Enabled", 1}),
		registry(Item{ID: "delivery", Group: "Tło", Title: "Wysyłanie aktualizacji innym komputerom", Effect: Small, Admin: true, Options: onOff("Jak w Windowsie", "Wyłączone"),
			Note: "Windows Update potrafi wymieniać się pobranymi aktualizacjami z innymi komputerami. Wyłączenie ma sens przy słabym albo płatnym łączu.",
			Cost: "W Ustawieniach pojawi się napis, że tą opcją zarządza organizacja. To normalne."},
			map[string]uint32{"on": 1, "off": 0}, false, number{machine, delivery, "DODownloadMode", 1}),
	}
	if build() >= windows11 {
		tweaks = slices.Insert(tweaks, 2, windowedGames())
	}
	hags := number{machine, graphicsKey, "HwSchMode", 0}
	if hags.exists() { // wpis tworzy sterownik karty, która to umie
		tweaks = append(tweaks, registry(Item{ID: "hags", Group: "Gry", Title: "Hardware-accelerated GPU scheduling", Effect: Small, Admin: true, Needs: "restart", Options: onOff("Włączone", "Wyłączone"),
			Note: "GPU sam układa kolejkę swojej pracy. Potrzebuje tego DLSS Frame Generation. Na starszych kartach zwykle nie daje nic, a czasem powoduje przycięcia."},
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
		Item: Item{ID: "windowed", Group: "Gry", Title: "Optymalizacja gier w oknie", Effect: Real, Suggested: "on", Options: onOff("Włączona", "Wyłączona"),
			Note: "Starsze gry na DirectX 10 i 11 w trybie okna albo borderless dostają nowszy sposób wyświetlania. Mniejszy input lag i działający VRR."},
		read: func() (string, error) {
			if strings.Contains(read(), flag+"=1") {
				return "on", nil
			}
			return "off", nil
		},
		write: func(value string) error {
			// W tym samym wpisie są też inne ustawienia grafiki, więc zmienia się tylko jeden fragment.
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
		Item: Item{ID: "mouse", Group: "Gry", Title: "Akceleracja myszy", Effect: Taste, Options: onOff("Włączona", "Wyłączona"),
			Note: "Windows nazywa to „Zwiększ precyzję wskaźnika”. Kursor przesuwa się wtedy tym dalej, im szybszy jest ruch. Gracze FPS zwykle to wyłączają."},
		read: func() (string, error) {
			var values [3]int32
			err := parameters(getMouse, 0, unsafe.Pointer(&values), 0)
			return map[bool]string{true: "on", false: "off"}[values[2] != 0], err
		},
		write: func(value string) error {
			values := [3]int32{0, 0, 0}
			if value == "on" {
				values = [3]int32{6, 10, 1} // zwykłe wartości Windowsa
			}
			return parameters(setMouse, 0, unsafe.Pointer(&values), saveAndTell)
		},
	}
}

func animations() tweak {
	return tweak{
		Item: Item{ID: "animations", Group: "Pulpit", Title: "Animacje Windowsa", Effect: Taste, Options: onOff("Włączone", "Wyłączone"),
			Note: "Bez nich okna i menu pojawiają się od razu. Komputer nie jest szybszy, ale tak się wydaje.",
			Cost: "Wyłączy to też animacje w Blackboxie i na wielu stronach, bo pytają o to samo ustawienie."},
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
	item := Item{ID: "power", Group: "Zasilanie", Title: "Plan zasilania", Effect: Real,
		Note: "Zrównoważony na nowych CPU i tak podbija zegary, gdy trzeba. Wysoka wydajność daje najwyżej kilka procent, za to grzeje też na pulpicie.",
		Cost: "Szybszy plan to więcej prądu i hałasu."}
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
			return "", errors.New("Windows nie podał planu")
		},
		write: SetPlan,
	}
}

// ActivePlan zwraca identyfikator bieżącego planu zasilania.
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

// SetPlan włącza plan, ale tylko taki, który już istnieje w systemie.
func SetPlan(plan string) error {
	id, ok := listPlans()[plan]
	if !ok {
		return errors.New("nie ma takiego planu zasilania")
	}
	if code, _, _ := choosePlan.Call(0, uintptr(unsafe.Pointer(&id))); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

// FastPlan to plan na czas gry.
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
	note := "Zapisuje RAM na dysk i całkiem wyłącza komputer. Potrzebuje do tego dużego pliku hiberfil.sys."
	if info, err := os.Stat(filepath.Join(windowsDrive(), "hiberfil.sys")); err == nil && info.Size() > 0 {
		note += fmt.Sprintf(" Teraz zajmuje on około %.0f GB i tyle odzyskasz na dysku systemowym.", float64(info.Size())/(1<<30))
	}
	item := Item{ID: "hibernation", Group: "Zasilanie", Title: "Hibernacja", Effect: Real, Admin: true, Options: onOff("Włączona", "Wyłączona"),
		Note: note, Cost: "Bez niej nie działa hibernacja i Fast Startup. Zwykłe uśpienie działa dalej. W laptopie lepiej ją zostawić."}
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

// knownService to usługa, którą da się wyłączyć bez psucia Windowsa. Pozostałych Blackbox nie rusza.
type knownService struct {
	name, title, note, cost string
	effect                  Effect
	suggested               string
}

var knownServices = []knownService{
	{"DiagTrack", "Telemetria Windowsa", "Zbiera dane o działaniu komputera i wysyła je do Microsoftu.", "", Small, "disabled"},
	{"WSearch", "Windows Search", "Indeksuje pliki, żeby szukanie w menu Start i Eksploratorze było szybkie. Na HDD potrafi mocno zajmować dysk.", "Szukanie plików będzie wolniejsze, a w Outlooku może nie działać.", Small, ""},
	{"SysMain", "SysMain (dawniej Superfetch)", "Wczytuje z góry programy, których często używasz. Na SSD różnica jest prawie żadna w obie strony. Na HDD czasem zajmuje dysk po starcie.", "", Small, ""},
	{"Spooler", "Drukowanie", "Potrzebna tylko do drukowania, także do pliku PDF.", "Drukarki i „Microsoft Print to PDF” przestaną działać.", Small, ""},
	{"MapsBroker", "Mapy offline", "Aktualizuje mapy pobrane w aplikacji Mapy.", "", Small, "disabled"},
	{"lfsvc", "Geolokalizacja", "Podaje programom położenie komputera.", "Pogoda i mapy nie będą znały Twojego miejsca.", Small, ""},
	{"WMPNetworkSvc", "Udostępnianie multimediów", "Udostępnia bibliotekę Windows Media Player w sieci domowej.", "", Small, ""},
	{"RemoteRegistry", "Rejestr zdalny", "Pozwala innym komputerom w sieci zmieniać rejestr. W domu niepotrzebna.", "", Steady, "disabled"},
	{"RetailDemo", "Tryb pokazowy", "Służy komputerom na wystawach w sklepach.", "", Small, ""},
	{"Fax", "Faks", "Wysyła i odbiera faksy.", "", Small, ""},
}

var startKinds = map[uint32]string{2: "auto", 3: "manual", 4: "disabled"}

func (k knownService) tweak() tweak {
	return tweak{
		Item: Item{ID: "service-" + k.name, Group: "Usługi", Title: k.title, Note: k.note, Cost: k.cost, Effect: k.effect, Suggested: k.suggested, Admin: true,
			Options: []Option{{"auto", "Automatycznie"}, {"manual", "Gdy potrzebna"}, {"disabled", "Wyłączona"}}},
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
			return "", errors.New("to nie jest zwykła usługa")
		},
		write: func(value string) error {
			for number, kind := range startKinds {
				if kind == value {
					return configure(k.name, number)
				}
			}
			return errors.New("nieznany sposób uruchamiania")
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
		controlService.Call(service, controlStop, uintptr(unsafe.Pointer(&status))) // zatrzymana usługa nie musi czekać na restart
	}
	return nil
}

// firmware czyta tabele, w których płyta opisuje swoje części, np. kości RAM.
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
