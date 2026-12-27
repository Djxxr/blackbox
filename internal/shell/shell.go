// Package shell connects Blackbox with the desktop: the window, the icon next to the clock, starting with the system.
package shell

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
)

const windowSize = "--window-size=1320,880"

// ErrDeclined means that a person didn't agree to higher rights. It isn't a failure.
var ErrDeclined = errors.New("administrator access wasn't approved")

// Tray is the actions from the icon's menu.
type Tray struct {
	Open         func()
	Quit         func()
	Autostart    func() bool
	SetAutostart func(bool) error
}

// OpenWindow shows the program in a separate window, without the browser's bars. Thanks to its own profile
// the window doesn't mix with the user's tabs, history or extensions.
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
		return fmt.Errorf("the window couldn't be opened: %w", err)
	}
	return nil
}
