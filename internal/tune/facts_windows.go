package tune

import (
	"strings"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/graphics"
	"blackbox/internal/winreg"
)

var (
	eachDisplay  = user32.NewProc("EnumDisplayDevicesW")
	displayModes = user32.NewProc("EnumDisplaySettingsW")
	tickCount    = kernel32.NewProc("GetTickCount64")
)

// displayDevice to DISPLAY_DEVICEW.
type displayDevice struct {
	size  uint32
	name  [32]uint16
	text  [128]uint16
	flags uint32
	id    [128]uint16
	key   [128]uint16
}

// displayMode is DEVMODEW in the version for a screen.
type displayMode struct {
	device                          [32]uint16
	version, driver, size, extra    uint16
	fields                          uint32
	x, y                            int32
	orientation, output             uint32
	color, duplex, resolution, tile int16
	collate                         int16
	form                            [32]uint16
	inches                          uint16
	bits, width, height             uint32
	flags, frequency                uint32
	rest                            [8]uint32
}

const (
	attached    = 1
	mirroring   = 8
	currentMode = 0xffffffff
	mostModes   = 4000
)

func displays() []Display {
	var found []Display
	for i := range uintptr(16) {
		device := displayDevice{size: uint32(unsafe.Sizeof(displayDevice{}))}
		if ok, _, _ := eachDisplay.Call(0, i, uintptr(unsafe.Pointer(&device)), 0); ok == 0 {
			break
		}
		if device.flags&attached == 0 || device.flags&mirroring != 0 {
			continue
		}
		name := uintptr(unsafe.Pointer(&device.name[0]))
		now := displayMode{size: uint16(unsafe.Sizeof(displayMode{}))}
		if ok, _, _ := displayModes.Call(name, currentMode, uintptr(unsafe.Pointer(&now))); ok == 0 {
			continue
		}
		display := Display{Name: monitorName(name, len(found)), Width: int(now.width), Height: int(now.height), Now: int(now.frequency), Best: int(now.frequency)}
		for mode := range uintptr(mostModes) {
			other := displayMode{size: uint16(unsafe.Sizeof(displayMode{}))}
			if ok, _, _ := displayModes.Call(name, mode, uintptr(unsafe.Pointer(&other))); ok == 0 {
				break
			}
			if other.width == now.width && other.height == now.height {
				display.Best = max(display.Best, int(other.frequency))
			}
		}
		found = append(found, display)
	}
	return found
}

func monitorName(adapter uintptr, index int) string {
	monitor := displayDevice{size: uint32(unsafe.Sizeof(displayDevice{}))}
	eachDisplay.Call(adapter, 0, uintptr(unsafe.Pointer(&monitor)), 0)
	number := string(rune('1' + index))
	// General names like "Generic PnP Monitor" say nothing, and the number is visible in Settings too.
	if name := strings.TrimSpace(syscall.UTF16ToString(monitor.text[:])); name != "" && !strings.Contains(name, "PnP") {
		return number + " (" + name + ")"
	}
	return number
}

func exists(path string) bool {
	key, err := winreg.Open(winreg.Machine, path, winreg.View64)
	if err == nil {
		key.Close()
	}
	return err == nil
}

// Gather reads facts about the system. Everything is available on a standard account.
func Gather() Facts {
	milliseconds, _, _ := tickCount.Call()
	facts := Facts{
		Displays: displays(), Uptime: time.Duration(milliseconds) * time.Millisecond, Portable: portable(),
		PlanSaver: ActivePlan() == "a1841308-3541-4fab-bc81-f71556f20b4a",
		RestartPending: exists(`SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending`) ||
			exists(`SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired`),
	}
	facts.Sticks, facts.Slots = parseSticks(firmware())
	if key, err := winreg.Open(winreg.Machine, `SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management`, winreg.View64); err == nil {
		facts.NoPagefile = strings.Trim(key.Text("PagingFiles"), "; ") == "" && strings.Trim(key.Text("ExistingPageFiles"), "; ") == ""
		key.Close()
	}
	if key, err := winreg.Open(winreg.Machine, `SYSTEM\CurrentControlSet\Control\DeviceGuard\Scenarios\HypervisorEnforcedCodeIntegrity`, winreg.View64); err == nil {
		if value, ok := key.Number("Enabled"); ok {
			on := value == 1
			facts.MemoryIntegrity = &on
		}
		key.Close()
	}
	facts.GameDriverAge = driverAge()
	facts.Broken = brokenDevices()
	return facts
}

// driverAge gives the age of the main graphics card's driver.
func driverAge() time.Duration {
	cards := graphics.Cards()
	key, err := winreg.Open(winreg.Machine, `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`, winreg.View64)
	if len(cards) == 0 || err != nil {
		return 0
	}
	defer key.Close()
	var age time.Duration
	key.Each(winreg.View64, func(_ string, card winreg.Key) {
		if at, err := time.Parse("1-2-2006", card.Text("DriverDate")); err == nil && card.Text("DriverDesc") == cards[0].Name {
			age = time.Since(at)
		}
	})
	return age
}

// SystemScreens is the Windows screens the window may lead to.
func SystemScreens() []string {
	return []string{"ms-settings:display-advanced", "windowsdefender://coreisolation", "ms-settings:windowsupdate", "ms-settings:storagesense"}
}
