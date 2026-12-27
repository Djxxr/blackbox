package shell

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"blackbox/internal/language"
)

const (
	desktopFile = "blackbox.desktop"
	oldName     = "czarna-skrzynka" // the name up to version 0.3
)

func browsers() []string {
	var found []string
	for _, name := range []string{"chromium", "google-chrome-stable", "google-chrome", "brave", "brave-browser", "microsoft-edge-stable", "vivaldi-stable"} {
		if path, err := exec.LookPath(name); err == nil {
			found = append(found, path)
		}
	}
	return found
}

func openAnywhere(address string) error { return exec.Command("xdg-open", address).Run() }

// Directory is the place for recordings.
func Directory() (string, error) {
	if base := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(base) {
		return filepath.Join(base, "blackbox"), nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local/share/blackbox"), err
}

// OldDirectory is the place for recordings from when the program was called Czarna skrzynka.
func OldDirectory() string {
	directory, _ := Directory()
	return filepath.Join(filepath.Dir(directory), oldName)
}

// AdoptAutostart changes the entry of the old version to the new one, but only if that one existed.
func AdoptAutostart() error {
	path, err := autostartPath()
	if err != nil {
		return err
	}
	old := filepath.Join(filepath.Dir(path), oldName+".desktop")
	if _, err := os.Stat(old); err != nil {
		return nil
	}
	return errors.Join(SetAutostart(true), os.Remove(old))
}

// Elevate runs the same program through pkexec. The password is typed in the system's window, Blackbox doesn't see it.
func Elevate(arguments ...string) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return errors.New("the pkexec program from the polkit package is missing")
	}
	err = exec.Command(pkexec, append([]string{program}, arguments...)...).Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && (exit.ExitCode() == 126 || exit.ExitCode() == 127) {
		return ErrDeclined
	}
	return err
}

// ElevateAndWait is here because of Windows. Here Elevate waits too.
func ElevateAndWait(arguments ...string) error { return Elevate(arguments...) }

// Notify shows a desktop notification. Only newer versions of notify-send support clicking.
func Notify(title, text string, open func()) {
	title, text = language.T(title), language.T(text)
	go func() {
		output, err := exec.Command("notify-send", "--app-name=Blackbox", "--icon=blackbox", "--action=open="+language.T("Open"), title, text).Output()
		if err != nil {
			exec.Command("notify-send", title, text).Run()
			return
		}
		if strings.TrimSpace(string(output)) == "open" {
			open()
		}
	}()
}

// OpenPath shows a folder in the file manager.
func OpenPath(path string) error { return exec.Command("xdg-open", path).Start() }

var errWindowsOnly = errors.New("this only works on Windows")

// OpenWeb opens a page in the ordinary browser.
func OpenWeb(address string) error { return openAnywhere(address) }

func OpenDriverSite() error { return errWindowsOnly }

func OpenScreen(string) error { return errWindowsOnly }

func OpenApps() error { return errWindowsOnly }

func OpenStartupSettings() error {
	return errors.New("on Linux all entries can be changed in Blackbox")
}

// Run shows the icon next to the clock, if the desktop has a place for it, and waits for the end.
func Run(tray Tray) {
	stop := make(chan struct{})
	defer close(stop)
	go showIcon(tray, stop)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	<-signals
	tray.Quit()
}

func AttachConsole() {}

func Detach(command *exec.Cmd) { command.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func autostartPath() (string, error) {
	base, err := os.UserConfigDir()
	return filepath.Join(base, "autostart", desktopFile), err
}

func Autostart() bool {
	path, err := autostartPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

func SetAutostart(on bool) error {
	path, err := autostartPath()
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeLauncher(path, " run")
}

// AddToMenu adds the program to the program menu.
func AddToMenu(icon []byte) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	picture := filepath.Join(home, ".local/share/icons/hicolor/scalable/apps/blackbox.svg")
	if err := errors.Join(os.MkdirAll(filepath.Dir(picture), 0o755), os.WriteFile(picture, icon, 0o644)); err != nil {
		return "", err
	}
	path := filepath.Join(home, ".local/share/applications", desktopFile)
	return path, writeLauncher(path, "")
}

func writeLauncher(path, arguments string) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	entry := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=Blackbox\nComment=System diagnostics\n"+
		"Exec=%q%s\nIcon=blackbox\nCategories=System;Monitor;\nTerminal=false\n", program, arguments)
	return errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(entry), 0o644))
}

// MoveAutostart points autostart to this program if it was on for another Blackbox file.
func MoveAutostart() error {
	if !Autostart() {
		return nil
	}
	return SetAutostart(true)
}
