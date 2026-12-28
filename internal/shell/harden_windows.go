package shell

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func Harden() {
	const systemOnly = 0x800
	if call := syscall.NewLazyDLL("kernel32.dll").NewProc("SetDefaultDllDirectories"); call.Find() == nil {
		call.Call(systemOnly)
	}
}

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
