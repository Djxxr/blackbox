package run

import (
	"os/exec"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	noWindow       = 0x08000000
	consoleCharset = 1 // strona kodowa konsoli, w Polsce zwykle 852
)

var toWide = syscall.NewLazyDLL("kernel32.dll").NewProc("MultiByteToWideChar")

func hide(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow}
}

func fromConsole(output []byte) []byte {
	wide := make([]uint16, len(output)) // jeden bajt daje najwyżej jeden znak
	size, _, _ := toWide.Call(consoleCharset, 0, uintptr(unsafe.Pointer(&output[0])), uintptr(len(output)),
		uintptr(unsafe.Pointer(&wide[0])), uintptr(len(wide)))
	return []byte(string(utf16.Decode(wide[:size])))
}
