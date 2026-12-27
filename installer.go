package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"blackbox/internal/cooling"
	"blackbox/internal/settings"
	"blackbox/internal/setup"
	"blackbox/internal/shell"
	"blackbox/internal/update"
)

const mostUpdate = 200 << 20

func quietly(arguments []string) bool {
	return slices.Contains(arguments, "/quiet") || slices.Contains(arguments, "--quiet") || slices.Contains(arguments, "/S")
}

// installer handles `install` and `uninstall`, also from Windows Settings, winget and the terminal.
func installer(command string, arguments []string) error {
	shell.AttachConsole()
	asAdmin := func(command string, arguments ...string) error {
		if setup.Admin() {
			return setupAsAdmin(command, arguments)
		}
		return shell.ElevateAndWait(append([]string{command}, arguments...)...)
	}
	if command == "install" {
		if err := asAdmin(setup.CommandInstall); err != nil {
			return err
		}
		if quietly(arguments) {
			return nil
		}
		return startInstalled("")
	}

	directory, err := shell.Directory()
	if err != nil {
		return err
	}
	settings.Open(directory) // the question has to be in the chosen language
	goOn, data := setup.AskRemove()
	if quietly(arguments) {
		goOn, data = true, false
	}
	data = data || slices.Contains(arguments, "/data") || slices.Contains(arguments, "--data")
	if !goOn {
		return nil
	}
	if running, err := connect(directory); err == nil { // records from this account
		if err := running.stop(filepath.Join(directory, instanceFile)); err != nil {
			return err
		}
	}
	user, _ := cooling.User()
	if err := asAdmin(setup.CommandRemove, user); err != nil {
		return err
	}
	err = shell.SetAutostart(false)
	if data {
		err = errors.Join(err, os.RemoveAll(directory))
	}
	return err
}

// startInstalled runs the installed program on the standard account. It replaces the one that is running.
// With `continueCommand` it opens no window.
func startInstalled(command string) error {
	program, err := setup.Program()
	if err != nil {
		return err
	}
	process := exec.Command(program)
	if command != "" {
		process.Args = append(process.Args, command)
	}
	shell.Detach(process)
	return process.Start()
}

// setupAsAdmin runs in the administrator process.
func setupAsAdmin(command string, arguments []string) error {
	switch command {
	case setup.CommandInstall:
		own, err := os.Executable()
		if err != nil {
			return err
		}
		source, err := os.Open(own)
		if err != nil {
			return err
		}
		defer source.Close()
		return setup.Install(source, version)
	case setup.CommandUpdate:
		if len(arguments) != 2 {
			return errors.New("Blackbox runs this command by itself")
		}
		return updateAsAdmin(arguments[0], arguments[1])
	case setup.CommandRemove:
		user := ""
		if len(arguments) > 0 {
			user = arguments[0]
		}
		return setup.Remove(user)
	}
	return errors.New("unknown command")
}

// updateAsAdmin checks the signature and the sum once more, on the very content it is about to install. The file is in the user's folder,
// so any program on this account could have swapped it between the download and the approval.
func updateAsAdmin(path, description string) error {
	read := func(path string, most int64) ([]byte, error) {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		return io.ReadAll(io.LimitReader(file, most))
	}
	signed, err := read(description, 64<<10)
	if err != nil {
		return err
	}
	release, err := update.Verify(signed)
	if err != nil {
		return err
	}
	if !update.Newer(release.Version, version) {
		return fmt.Errorf("version %s isn't newer", release.Version)
	}
	program, err := read(path, mostUpdate)
	if err != nil {
		return err
	}
	var whole bytes.Buffer
	if err := update.Copy(&whole, bytes.NewReader(program), release.Files[runtime.GOOS]); err != nil {
		return err
	}
	return setup.Install(&whole, release.Version)
}
