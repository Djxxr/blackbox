// Package setup instaluje Blackboxa w systemie i usuwa go bez śladu.
//
// Zainstalowany program leży tam, gdzie zapisuje tylko administrator, więc nic z konta użytkownika nie podmieni pliku,
// o którego uruchomienie z prawami administratora pyta potem Windows.
package setup

// Komendy dla procesu administratora.
const (
	CommandInstall = "setup-install"
	CommandUpdate  = "setup-update"
	CommandRemove  = "setup-remove"
)

func Known(command string) bool {
	return command == CommandInstall || command == CommandUpdate || command == CommandRemove
}

// State mówi, co jest w systemie.
type State struct {
	Here    bool   `json:"here"`    // ten program działa z miejsca instalacji
	Version string `json:"version"` // zainstalowana wersja, pusta gdy żadnej
	Managed bool   `json:"managed"` // zainstalował go menedżer pakietów i on go aktualizuje
}

// Icon ustawia program główny, bo to on ma ją w sobie. Potrzebuje jej menu na Linuksie.
var Icon []byte
