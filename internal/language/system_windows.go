package language

import "syscall"

func systemPolish() bool {
	const primary, polish = 0x3ff, 0x15
	language, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()
	return language&primary == polish
}
