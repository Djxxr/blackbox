// Package shell handles the window, tray icon and autostart.
package shell

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
)

const windowSize = "--window-size=1320,880"

var ErrDeclined = errors.New("administrator access wasn't approved")

type Tray struct {
	Open         func()
	Quit         func()
	Autostart    func() bool
	SetAutostart func(bool) error
}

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
