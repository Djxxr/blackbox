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
	oldName     = "czarna-skrzynka" // nazwa do wersji 0.3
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

// Directory to miejsce na nagrania.
func Directory() (string, error) {
	if base := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(base) {
		return filepath.Join(base, "blackbox"), nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local/share/blackbox"), err
}

// OldDirectory to miejsce na nagrania, gdy program nazywał się Czarna skrzynka.
func OldDirectory() string {
	directory, _ := Directory()
	return filepath.Join(filepath.Dir(directory), oldName)
}

// AdoptAutostart zamienia wpis starej wersji na nowy, ale tylko jeśli tamten istniał.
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

// Elevate uruchamia ten sam program przez pkexec. Hasło wpisuje się w oknie systemu, Blackbox go nie widzi.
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

// Notify pokazuje powiadomienie pulpitu. Kliknięcie obsługują tylko nowsze wersje notify-send.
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

// OpenPath pokazuje katalog w menedżerze plików.
func OpenPath(path string) error { return exec.Command("xdg-open", path).Start() }

var errWindowsOnly = errors.New("this only works on Windows")

func OpenDriverSite() error { return errWindowsOnly }

func OpenScreen(string) error { return errWindowsOnly }

func OpenApps() error { return errWindowsOnly }

func OpenStartupSettings() error {
	return errors.New("on Linux all entries can be changed in Blackbox")
}

// Run czeka na zakończenie. Na Linuksie okno otwiera się z menu programów, bez ikony przy zegarze.
func Run(tray Tray) {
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

// AddToMenu dodaje program do menu programów.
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

// MoveAutostart przepisuje autostart na ten program, jeśli był włączony dla innego pliku Blackboxa.
func MoveAutostart() error {
	if !Autostart() {
		return nil
	}
	return SetAutostart(true)
}
