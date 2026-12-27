package process

import (
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"blackbox/internal/meter"
)

const CanQuiet = true

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	user32           = syscall.NewLazyDLL("user32.dll")
	getPriority      = kernel32.NewProc("GetPriorityClass")
	setPriority      = kernel32.NewProc("SetPriorityClass")
	getInformation   = kernel32.NewProc("GetProcessInformation")
	setInformation   = kernel32.NewProc("SetProcessInformation")
	isCritical       = kernel32.NewProc("IsProcessCritical")
	eachWindow       = user32.NewProc("EnumWindows")
	getWindowProcess = user32.NewProc("GetWindowThreadProcessId")
	isVisible        = user32.NewProc("IsWindowVisible")
	postMessage      = user32.NewProc("PostMessageW")
)

const (
	terminate, change, query = 0x0001, 0x0200, 0x1000
	idlePriority             = 0x40
	normalPriority           = 0x20
	powerThrottling          = 4
	executionSpeed           = 1
	closeMessage             = 0x0010
	stillActive              = 259
)

var untouchable = names("System", "Registry", "Memory Compression", "Secure System", "smss.exe", "csrss.exe", "wininit.exe", "winlogon.exe", "services.exe",
	"lsass.exe", "LsaIso.exe", "svchost.exe", "fontdrvhost.exe", "dwm.exe", "explorer.exe", "sihost.exe", "ctfmon.exe", "taskhostw.exe", "audiodg.exe",
	"conhost.exe", "RuntimeBroker.exe", "WmiPrvSE.exe", "WUDFHost.exe", "dasHost.exe", "TrustedInstaller.exe", "TiWorker.exe", "LogonUI.exe",
	"ShellExperienceHost.exe", "StartMenuExperienceHost.exe", "ApplicationFrameHost.exe", "UserOOBEBroker.exe",
	"MsMpEng.exe", "MpDefenderCoreService.exe", "NisSrv.exe", "SecurityHealthService.exe", "SecurityHealthSystray.exe", "SgrmBroker.exe", "smartscreen.exe",
	"blackbox.exe", "blackbox-sensors.exe")

func names(list ...string) map[string]bool {
	set := map[string]bool{}
	for _, name := range list {
		set[strings.ToLower(name)] = true
	}
	return set
}

// open opens a process and checks that it is really the same one, not a new one with the same number.
func open(id meter.ID, access uint32) (syscall.Handle, error) {
	if id.PID <= 4 {
		return 0, ErrProtected
	}
	handle, err := syscall.OpenProcess(access|query, false, id.PID)
	if err != nil {
		return 0, err
	}
	var created, ended, kernel, user syscall.Filetime
	err = syscall.GetProcessTimes(handle, &created, &ended, &kernel, &user)
	if err == nil && uint64(created.HighDateTime)<<32|uint64(created.LowDateTime) != id.Start {
		err = ErrGone
	}
	if err != nil {
		syscall.CloseHandle(handle)
		return 0, err
	}
	return handle, nil
}

func alive(id meter.ID) bool {
	handle, err := open(id, 0)
	if err != nil {
		return err == syscall.ERROR_ACCESS_DENIED // someone else's process exists, we just may not look at it
	}
	defer syscall.CloseHandle(handle)
	var code uint32
	return syscall.GetExitCodeProcess(handle, &code) == nil && code == stillActive
}

var wanted []uint32 // onWindow reads them, and End makes sure that there is one closing at a time

var onWindow = syscall.NewCallback(func(window, _ uintptr) uintptr {
	var pid uint32
	getWindowProcess.Call(window, uintptr(unsafe.Pointer(&pid)))
	if visible, _, _ := isVisible.Call(window); visible != 0 && slices.Contains(wanted, pid) {
		postMessage.Call(window, closeMessage, 0, 0)
	}
	return 1
})

// ask sends the program's windows the same thing as the cross on the title bar.
func ask(ids []meter.ID) {
	wanted = nil
	for _, id := range ids {
		if alive(id) {
			wanted = append(wanted, id.PID)
		}
	}
	eachWindow.Call(onWindow, 0)
}

func kill(id meter.ID) error {
	handle, err := open(id, terminate)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(handle)
	var critical int32
	if isCritical.Find() == nil {
		isCritical.Call(uintptr(handle), uintptr(unsafe.Pointer(&critical)))
	}
	if critical != 0 { // ending such a process causes a Blue Screen
		return ErrProtected
	}
	return syscall.TerminateProcess(handle, 1)
}

type throttling struct{ version, control, state uint32 }

func IsQuiet(id meter.ID) bool {
	handle, err := open(id, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(handle)
	priority, _, _ := getPriority.Call(uintptr(handle))
	return priority == idlePriority && throttled(handle)
}

func throttled(handle syscall.Handle) bool {
	power := throttling{version: 1}
	if getInformation.Find() != nil {
		return false
	}
	getInformation.Call(uintptr(handle), powerThrottling, uintptr(unsafe.Pointer(&power)), unsafe.Sizeof(power))
	return power.state&executionSpeed != 0
}

// Quiet turns on the same thing as Efficiency mode in Task Manager: the lowest priority and efficient cores.
// It returns the previous priority, so that it can be restored.
func Quiet(id meter.ID) (uint32, error) {
	handle, err := open(id, change)
	if err != nil {
		return 0, err
	}
	defer syscall.CloseHandle(handle)
	was, _, _ := getPriority.Call(uintptr(handle))
	if ok, _, err := setPriority.Call(uintptr(handle), idlePriority); ok == 0 {
		return 0, err
	}
	power(handle, executionSpeed, executionSpeed)
	return uint32(was), nil
}

// Normal restores the priority. Zero means normal.
func Normal(id meter.ID, priority uint32) error {
	handle, err := open(id, change)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(handle)
	if priority == 0 {
		priority = normalPriority
	}
	power(handle, 0, 0) // zero gives the decision to the system
	if ok, _, err := setPriority.Call(uintptr(handle), uintptr(priority)); ok == 0 {
		return err
	}
	return nil
}

// power doesn't report an error, because Windows 10 from before 2017 doesn't know this setting, and the priority works anyway.
func power(handle syscall.Handle, control, state uint32) {
	if setInformation.Find() == nil {
		settings := throttling{1, control, state}
		setInformation.Call(uintptr(handle), powerThrottling, uintptr(unsafe.Pointer(&settings)), unsafe.Sizeof(settings))
	}
}
