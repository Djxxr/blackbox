package run

import (
	"os/exec"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	noWindow       = 0x08000000
	consoleCharset = 1 // the console code page, usually 852 in Poland
)

var toWide = syscall.NewLazyDLL("kernel32.dll").NewProc("MultiByteToWideChar")

func hide(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow}
}

func fromConsole(output []byte) []byte {
	wide := make([]uint16, len(output)) // one byte gives at most one character
	size, _, _ := toWide.Call(consoleCharset, 0, uintptr(unsafe.Pointer(&output[0])), uintptr(len(output)),
		uintptr(unsafe.Pointer(&wide[0])), uintptr(len(wide)))
	return []byte(string(utf16.Decode(wide[:size])))
}
