package apps

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"

	"blackbox/internal/run"
	"blackbox/internal/winreg"
)

const (
	uninstallKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`
	winget       = "winget"
	store        = "msstore"
	quietly      = "--disable-interactivity"
	agree        = "--accept-source-agreements"
)

// Entries without a source are known to winget by a registry address or the full name of a store app.
var localID = regexp.MustCompile(`^(ARP\\(Machine|User)\\(X64|X86|Arm64)|MSIX)\\[^"<>|*?\x00-\x1f]{1,250}$`)

func removable(id string) bool { return localID.MatchString(id) }

type windowsManager struct{ program string }

// managers finds winget. A standard account has it in the path, the administrator process takes it straight from the system package.
func managers() []manager {
	if path, err := exec.LookPath("winget.exe"); err == nil && !trusted {
		return []manager{&windowsManager{path}}
	}
	if path := packaged(); path != "" {
		return []manager{&windowsManager{path}}
	}
	return nil
}

// trusted turns on the administrator process: an alias in the user's folder could then lead to someone else's program.
var trusted bool

func packaged() string {
	kernel := syscall.NewLazyDLL("kernel32.dll")
	byFamily, pathOf := kernel.NewProc("GetPackagesByPackageFamily"), kernel.NewProc("GetPackagePathByFullName")
	if byFamily.Find() != nil || pathOf.Find() != nil {
		return ""
	}
	family, _ := syscall.UTF16PtrFromString("Microsoft.DesktopAppInstaller_8wekyb3d8bbwe")
	var count, length uint32
	byFamily.Call(uintptr(unsafe.Pointer(family)), uintptr(unsafe.Pointer(&count)), 0, uintptr(unsafe.Pointer(&length)), 0)
	if count == 0 || length == 0 || length > 1<<16 {
		return ""
	}
	names, buffer := make([]*uint16, count), make([]uint16, length)
	if code, _, _ := byFamily.Call(uintptr(unsafe.Pointer(family)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&names[0])),
		uintptr(unsafe.Pointer(&length)), uintptr(unsafe.Pointer(&buffer[0]))); code != 0 {
		return ""
	}
	for _, name := range names {
		path := make([]uint16, 1024)
		size := uint32(len(path))
		if code, _, _ := pathOf.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&path[0]))); code != 0 {
			continue
		}
		program := filepath.Join(syscall.UTF16ToString(path), "winget.exe")
		if _, err := os.Stat(program); err == nil && strings.Contains(strings.ToLower(program), `\windowsapps\microsoft.desktopappinstaller_`) {
			return program
		}
	}
	return ""
}

func (w *windowsManager) name() string { return winget }
func (w *windowsManager) whole() bool  { return false }

func (w *windowsManager) ask(ctx context.Context, arguments ...string) (string, error) {
	command := run.Hidden(ctx, w.program, append(arguments, quietly)...)
	output, err := command.Output()
	return string(run.Decode(output)), explain(err)
}

func (w *windowsManager) installed(ctx context.Context) ([]App, error) {
	text, err := w.ask(ctx, "list", agree)
	apps := fromTable(parseTable(text))
	if len(apps) == 0 {
		if err == nil {
			err = errors.New("winget didn't return a list of programs")
		}
		return nil, err
	}
	enrich(apps)
	return apps, nil
}

func (w *windowsManager) search(ctx context.Context, text string) ([]App, error) {
	output, err := w.ask(ctx, "search", "--query", text, "--source", winget, agree)
	apps := []App{}
	for _, row := range parseTable(output) { // name, identifier, version and sometimes why it matched
		if len(row) >= 3 && Proper(row[1]) {
			apps = append(apps, App{ID: row[1], Name: row[0], Version: row[2], Source: winget})
		}
	}
	if len(apps) > 0 || errors.Is(err, errNothing) {
		err = nil
	}
	return apps, err
}

// fromTable: name, identifier, version, newer version (this column may be missing), source.
func fromTable(rows [][]string) []App {
	var apps []App
	for _, row := range rows {
		if len(row) < 3 || row[1] == "" {
			continue
		}
		app := App{Name: row[0], ID: row[1], Version: row[2]}
		switch {
		case len(row) >= 5:
			app.Available, app.Source = row[3], row[4]
		case len(row) == 4:
			app.Source = row[3]
		}
		if !Proper(app.ID) && !removable(app.ID) {
			continue // a cut identifier is of no use
		}
		app.System = strings.HasPrefix(app.ID, `MSIX\Microsoft.`) || strings.HasPrefix(app.ID, `MSIX\MicrosoftWindows.`)
		apps = append(apps, app)
	}
	return apps
}

// enrich adds what winget doesn't give, from the registry: publisher, size, date and folder.
func enrich(apps []App) {
	type entry struct {
		publisher, date, location string
		size                      int64
		hidden                    bool
	}
	byKey, byName := map[string]entry{}, map[string]entry{}
	for _, place := range []struct {
		root         syscall.Handle
		view         uint32
		scope, width string
	}{{winreg.Machine, winreg.View64, "Machine", "X64"}, {winreg.Machine, winreg.View32, "Machine", "X86"}, {winreg.User, winreg.View64, "User", "X64"}} {
		key, err := winreg.Open(place.root, uninstallKey, place.view)
		if err != nil {
			continue
		}
		key.Each(place.view, func(name string, item winreg.Key) {
			kilobytes, _ := item.Number("EstimatedSize")
			hidden, _ := item.Number("SystemComponent")
			one := entry{item.Text("Publisher"), item.Text("InstallDate"), strings.Trim(item.Text("InstallLocation"), `" `), int64(kilobytes) << 10, hidden == 1}
			byKey[strings.ToLower(`ARP\`+place.scope+`\`+place.width+`\`+name)] = one
			byName[strings.ToLower(item.Text("DisplayName"))] = one
		})
		key.Close()
	}
	for i := range apps {
		app := &apps[i]
		one, found := byKey[strings.ToLower(app.ID)]
		if !found {
			one = byName[strings.ToLower(app.Name)]
		}
		app.Publisher, app.Size, app.Location = one.publisher, one.size, one.location
		if len(one.date) == 8 {
			app.Installed = one.date[:4] + "-" + one.date[4:6] + "-" + one.date[6:]
		}
		app.System = app.System || one.hidden
	}
}

func (w *windowsManager) run(ctx context.Context, operation Operation, app App) error {
	if app.ID == "" {
		return errors.New("choose a program")
	}
	arguments := map[Operation][]string{
		Install: {"install", "--silent", "--accept-package-agreements"},
		Update:  {"upgrade", "--silent", "--accept-package-agreements", "--include-unknown"},
		Remove:  {"uninstall", "--silent"},
	}[operation]
	if arguments == nil {
		return errors.New("unknown action")
	}
	arguments = append(arguments, "--id", app.ID, "--exact", agree)
	if app.Source == winget || app.Source == store {
		arguments = append(arguments, "--source", app.Source)
	}
	_, err := w.ask(ctx, arguments...)
	return err
}

var (
	errNothing = errors.New("winget doesn't know such a program")
	errElevate = errors.New("this installer doesn't work as administrator")
)

// explain translates winget's codes. The list comes from its documentation.
func explain(err error) error {
	var failed *exec.ExitError
	if !errors.As(err, &failed) {
		return err
	}
	switch code := uint32(failed.ExitCode()); code {
	case 0x8A150014:
		return errNothing
	case 0x8A150056:
		return errElevate
	case 0x8A15002B, 0x8A15004F:
		return errors.New("there is no newer version for this computer")
	case 0x8A150011:
		return errors.New("the downloaded file has a different checksum than it should, so winget didn't run it")
	case 0x8A150019:
		return errors.New("an administrator is needed")
	case 0x8A150030:
		return errors.New("this program's uninstaller reported an error or was closed")
	case 0x8A150068:
		return errors.New("the version of this program is pinned in winget")
	case 0x8A150101, 0x8A150103, 0x8A150111:
		return errors.New("the program is open. Close it and try again")
	case 0x8A150102:
		return errors.New("another installation is running, e.g. a Windows update")
	case 0x8A150104:
		return errors.New("another program that this one needs is missing")
	case 0x8A150105:
		return errors.New("there isn't enough disk space")
	case 0x8A150107:
		return errors.New("there is no internet")
	case 0x8A150109, 0x8A15010B:
		return nil // installed, only waiting for a restart
	case 0x8A15010A:
		return errors.New("restart the computer first")
	case 0x8A15010C:
		return errors.New("cancelled in the installer or Windows prompt")
	case 0x8A15010D:
		return errors.New("another version is already installed")
	case 0x8A15010E:
		return errors.New("a newer version is already installed")
	case 0x8A15010F:
		return errors.New("your organization's policies block this installation")
	default:
		return fmt.Errorf("the installer finished with code %#x", code)
	}
}

func homes() []home {
	user, _ := os.UserHomeDir()
	drive := filepath.VolumeName(os.Getenv("SystemRoot")) + `\`
	return []home{
		{os.Getenv("APPDATA"), "settings"}, {os.Getenv("LOCALAPPDATA"), "settings"}, {filepath.Join(user, `AppData\LocalLow`), "settings"},
		{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs"), "program"}, {filepath.Join(drive, "ProgramData"), "settings"},
		{filepath.Join(drive, "Program Files"), "program"}, {filepath.Join(drive, "Program Files (x86)"), "program"},
	}
}

// rootOnly: on Windows each installer asks for the administrator itself, so one approval for everything is only a convenience.
func rootOnly(string) bool { return false }
