package shell

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// Harden makes Windows look for libraries only in system32. Otherwise it would first load the one
// someone put next to the program, e.g. in the Downloads folder.
func Harden() {
	const systemOnly = 0x800
	if call := syscall.NewLazyDLL("kernel32.dll").NewProc("SetDefaultDllDirectories"); call.Find() == nil {
		call.Call(systemOnly)
	}
}

// CleanEnvironment leaves a process with administrator rights only what comes from Windows itself.
// Environment variables of a standard account can plant someone else's code on system tools.
func CleanEnvironment() {
	var path [syscall.MAX_PATH]uint16
	syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemWindowsDirectoryW").Call(uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	windows := syscall.UTF16ToString(path[:])
	if windows == "" {
		return
	}
	drive := filepath.VolumeName(windows)
	os.Clearenv()
	for name, value := range map[string]string{
		"SystemRoot": windows, "windir": windows, "SystemDrive": drive, "ComSpec": windows + `\System32\cmd.exe`,
		"TEMP": windows + `\Temp`, "TMP": windows + `\Temp`, "ProgramData": drive + `\ProgramData`, "ALLUSERSPROFILE": drive + `\ProgramData`,
		"ProgramFiles": drive + `\Program Files`, "ProgramFiles(x86)": drive + `\Program Files (x86)`, "PATHEXT": ".COM;.EXE",
		"PATH":         strings.Join([]string{windows + `\System32`, windows, windows + `\System32\Wbem`, windows + `\System32\WindowsPowerShell\v1.0`}, ";"),
		"PSModulePath": windows + `\System32\WindowsPowerShell\v1.0\Modules`,
	} {
		os.Setenv(name, value)
	}
}
