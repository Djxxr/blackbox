package language

import "syscall"

func system() string {
	const primary = 0x3ff
	language, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()
	return map[uintptr]string{0x15: "pl", 0x07: "de"}[language&primary]
}
