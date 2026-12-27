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

// installer obsługuje `install` i `uninstall`, także z Ustawień Windowsa, winget i terminala.
func installer(command string, arguments []string) error {
	shell.AttachConsole()
	asAdmin := func(command string, arguments ...string) error {
		if setup.Admin() {
			return setupAsAdmin(command, arguments)
		}
		return shell.Elevate(append([]string{command}, arguments...)...)
	}
	if command == "install" {
		if err := asAdmin(setup.CommandInstall); err != nil {
			return err
		}
		if quietly(arguments) {
			return nil
		}
		return startInstalled()
	}

	directory, err := shell.Directory()
	if err != nil {
		return err
	}
	settings.Open(directory) // pytanie ma być w wybranym języku
	goOn, data := setup.AskRemove()
	if quietly(arguments) {
		goOn, data = true, false
	}
	data = data || slices.Contains(arguments, "/data") || slices.Contains(arguments, "--data")
	if !goOn {
		return nil
	}
	if running, err := connect(directory); err == nil { // nagrywa z tego konta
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

// startInstalled uruchamia zainstalowany program na zwykłym koncie. Zastąpi on ten, który działa.
func startInstalled() error {
	program, err := setup.Program()
	if err != nil {
		return err
	}
	command := exec.Command(program)
	shell.Detach(command)
	return command.Start()
}

// setupAsAdmin działa w procesie administratora.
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
			return errors.New("tę komendę uruchamia sam Blackbox")
		}
		return updateAsAdmin(arguments[0], arguments[1])
	case setup.CommandRemove:
		user := ""
		if len(arguments) > 0 {
			user = arguments[0]
		}
		return setup.Remove(user)
	}
	return errors.New("nieznana komenda")
}

// updateAsAdmin sprawdza podpis i sumę jeszcze raz, na treści, którą naprawdę zainstaluje. Plik leży w katalogu użytkownika,
// więc między pobraniem a zgodą mógł go podmienić każdy program z tego konta.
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
		return fmt.Errorf("wersja %s nie jest nowsza", release.Version)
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
