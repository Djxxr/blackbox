// Package shell łączy Blackboxa z pulpitem: okno, ikona przy zegarze, start razem z systemem.
package shell

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
)

const windowSize = "--window-size=1320,880"

// ErrDeclined znaczy, że człowiek nie zgodził się na większe uprawnienia. To nie awaria.
var ErrDeclined = errors.New("bez zgody na uprawnienia administratora")

// Tray to czynności z menu ikony.
type Tray struct {
	Open         func()
	Quit         func()
	Autostart    func() bool
	SetAutostart func(bool) error
}

// OpenWindow pokazuje program w osobnym oknie, bez pasków przeglądarki. Własny profil sprawia,
// że okno nie miesza się z kartami, historią ani dodatkami użytkownika.
func OpenWindow(address, directory string) error {
	for _, browser := range browsers() {
		command := exec.Command(browser, "--app="+address, windowSize,
			"--user-data-dir="+filepath.Join(directory, "window"),
			"--no-first-run", "--no-default-browser-check", "--disable-sync", "--disable-extensions")
		if command.Start() == nil {
			go command.Wait()
			return nil
		}
	}
	if err := openAnywhere(address); err != nil {
		return fmt.Errorf("nie udało się otworzyć okna: %w", err)
	}
	return nil
}
