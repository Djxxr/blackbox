package inventory

import "strings"

// Words Blackbox wrote in snapshots before version 1.4, when its sources were in Polish.
var (
	oldKeys = strings.NewReplacer("komputer, 32 bity", "computer, 32-bit", "komputer", "computer", "użytkownika", "user's", "użytkownik", "user", "systemowa", "system",
		"sklep", "store", "usluga", "service", "urzadzenie", "device", "tymczasowy", "temporary")
	oldWords = strings.NewReplacer(" tymczasowy", " temporary", "Aktualizacja KB", "Update: KB", "Dysk ", "Disk ", "Serwer DNS ", "DNS server ",
		", kompilacja ", ", build ", "PATH, komputer", "PATH, computer", "PATH, użytkownik", "PATH, user",
		"usługa systemowa", "service system", "usługa użytkownika", "service user's")
	oldStates = [][2]string{
		{"wyłączony: ", "turned off: "}, {"wyłączone: ", "turned off: "}, {"turned off: wbudowana czynność Windowsa", "turned off: built-in Windows action"},
		{"wbudowana czynność Windowsa", "built-in Windows action"}, {"treść ", "content "}, {"zainstalowana", "installed"},
		{"przy starcie systemu", "at system start"}, {"automatycznie", "automatically"}, {"na żądanie", "on demand"},
		{"wyłączona", "turned off"}, {"wyłączony", "off"}, {"włączony", "on"},
	}
)
