package setup

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"blackbox/internal/cooling"
	"blackbox/internal/service"
)

const (
	program = "/usr/local/bin/blackbox-pc" // "blackbox" is also the name of a window manager
	entry   = "/usr/local/share/applications/blackbox.desktop"
	picture = "/usr/local/share/icons/hicolor/scalable/apps/blackbox.svg"
	stamp   = "/usr/local/share/blackbox/version"
	desktop = "[Desktop Entry]\nType=Application\nName=Blackbox\nComment=PC diagnostics and tools\nComment[pl]=Diagnostyka i narzędzia dla komputera\nComment[de]=Diagnose und Werkzeuge für den Computer\nExec=" + program + "\nIcon=blackbox\nCategories=System;Monitor;\nTerminal=false\n"
)

func Program() (string, error) { return program, nil }

func Now() State {
	own, _ := os.Executable()
	version, _ := os.ReadFile(stamp)
	return State{Here: own == program, Version: strings.TrimSpace(string(version)), Managed: strings.HasPrefix(own, "/usr/bin/") || strings.HasPrefix(own, "/opt/")}
}

func Admin() bool { return os.Geteuid() == 0 }

func Install(source io.Reader, version string) error {
	for _, path := range []string{program, entry, picture, stamp} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
	}
	file, err := os.OpenFile(program+".new", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, source)
	if err = errors.Join(err, file.Chmod(0o755), file.Close()); err != nil {
		os.Remove(program + ".new")
		return err
	}
	return errors.Join(os.Rename(program+".new", program), os.WriteFile(entry, []byte(desktop), 0o644), os.WriteFile(picture, Icon, 0o644), os.WriteFile(stamp, []byte(version+"\n"), 0o644))
}

func Remove(string) error {
	var errs []error
	if cooling.Status() != service.Missing {
		errs = append(errs, cooling.Command(cooling.CommandRemove, nil))
	}
	for _, path := range []string{program, entry, picture, stamp} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	os.Remove(filepath.Dir(stamp))
	return errors.Join(errs...)
}

// AskRemove: in the terminal the command itself is enough, and recordings are deleted only with --data.
func AskRemove() (goOn, data bool) { return true, false }
