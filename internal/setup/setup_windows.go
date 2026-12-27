package setup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"blackbox/internal/cooling"
	"blackbox/internal/frames"
	"blackbox/internal/helper"
	"blackbox/internal/language"
	"blackbox/internal/service"
	"blackbox/internal/watch"
	"blackbox/internal/winreg"
)

const (
	programName  = "blackbox.exe"
	uninstallKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\Blackbox`
	commonMenu   = 0x17 // CSIDL_COMMON_PROGRAMS
	untilRestart = 4
	yesNoCancel  = 0x3
	question     = 0x20
	foreground   = 0x10000
	answerYes    = 6
	answerCancel = 2
)

var (
	advapi32  = syscall.NewLazyDLL("advapi32.dll")
	shell32   = syscall.NewLazyDLL("shell32.dll")
	kernel32  = syscall.NewLazyDLL("kernel32.dll")
	ole32     = syscall.NewLazyDLL("ole32.dll")
	user32    = syscall.NewLazyDLL("user32.dll")
	createKey = advapi32.NewProc("RegCreateKeyExW")
	setValue  = advapi32.NewProc("RegSetValueExW")
	deleteKey = advapi32.NewProc("RegDeleteKeyExW")
)

func wide(text string) *uint16 {
	pointer, _ := syscall.UTF16PtrFromString(text)
	return pointer
}

// Program gives the path of the installed program.
func Program() (string, error) {
	folder, err := service.Folder()
	return filepath.Join(folder, programName), err
}

func Now() State {
	state := State{}
	if key, err := winreg.Open(winreg.Machine, uninstallKey, winreg.View64); err == nil {
		state.Version = key.Text("DisplayVersion")
		key.Close()
	}
	own, _ := os.Executable()
	program, err := Program()
	state.Here = err == nil && strings.EqualFold(own, program)
	return state
}

func Admin() bool { r, _, _ := shell32.NewProc("IsUserAnAdmin").Call(); return r != 0 }

// Install copies the given file into place and adds the program to the list in Settings. It runs as administrator.
func Install(source io.Reader, version string) error {
	program, err := Program()
	if err != nil {
		return err
	}
	folder := filepath.Dir(program)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	fresh := program + ".new"
	file, err := os.OpenFile(fresh, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	size, err := io.Copy(file, source)
	if err = errors.Join(err, file.Close()); err != nil {
		os.Remove(fresh)
		return err
	}
	return finish(program, fresh, version, size)
}

// finish replaces the program. A running file can't be overwritten, but it can be moved aside.
func finish(program, fresh, version string, size int64) error {
	old := program + ".old"
	os.Remove(old)
	if err := os.Rename(program, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the previous version is in use: %w", err)
	}
	if err := os.Rename(fresh, program); err != nil {
		os.Rename(old, program)
		return err
	}
	if os.Remove(old) != nil {
		moveLater(old)
	}
	menu, err := folderOf(commonMenu)
	if err == nil {
		err = shortcut(filepath.Join(menu, "Blackbox.lnk"), program, "PC diagnostics and tools")
	}
	return errors.Join(err, register(program, version, size))
}

func moveLater(path string) {
	kernel32.NewProc("MoveFileExW").Call(uintptr(unsafe.Pointer(wide(path))), 0, untilRestart)
}

func folderOf(kind uintptr) (string, error) {
	var path [syscall.MAX_PATH]uint16
	if code, _, _ := shell32.NewProc("SHGetFolderPathW").Call(0, kind, 0, 0, uintptr(unsafe.Pointer(&path[0]))); code != 0 {
		return "", fmt.Errorf("Windows didn't give the folder, code %#x", code)
	}
	return syscall.UTF16ToString(path[:]), nil
}

func register(program, version string, size int64) error {
	var key syscall.Handle
	code, _, _ := createKey.Call(uintptr(winreg.Machine), uintptr(unsafe.Pointer(wide(uninstallKey))), 0, 0, 0, uintptr(syscall.KEY_READ|syscall.KEY_WRITE|winreg.View64), 0, uintptr(unsafe.Pointer(&key)), 0)
	if code != 0 {
		return syscall.Errno(code)
	}
	defer syscall.RegCloseKey(key)
	for name, text := range map[string]string{
		"DisplayName": "Blackbox", "DisplayVersion": version, "Publisher": "djxxr", "DisplayIcon": program, "InstallLocation": filepath.Dir(program),
		"UninstallString": `"` + program + `" uninstall`, "QuietUninstallString": `"` + program + `" uninstall /quiet`,
	} {
		data := syscall.StringToUTF16(text)
		if code, _, _ := setValue.Call(uintptr(key), uintptr(unsafe.Pointer(wide(name))), 0, syscall.REG_SZ, uintptr(unsafe.Pointer(&data[0])), uintptr(2*len(data))); code != 0 {
			return syscall.Errno(code)
		}
	}
	for name, number := range map[string]uint32{"EstimatedSize": uint32(size >> 10), "NoModify": 1, "NoRepair": 1} {
		setValue.Call(uintptr(key), uintptr(unsafe.Pointer(wide(name))), 0, syscall.REG_DWORD, uintptr(unsafe.Pointer(&number)), 4)
	}
	return nil
}

// Remove removes the services, the shortcut, the entry and the folder. `user` is the account that may have been allowed to measure FPS.
func Remove(user string) error {
	errs := []error{cooling.Command(cooling.CommandRemove, nil), helper.Command(helper.CommandRemove), watch.Command(watch.CommandRemove)}
	if user != "" {
		frames.Allow(user, false)
	}
	if menu, err := folderOf(commonMenu); err == nil {
		if err := os.Remove(filepath.Join(menu, "Blackbox.lnk")); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	deleteKey.Call(uintptr(winreg.Machine), uintptr(unsafe.Pointer(wide(uninstallKey))), uintptr(winreg.View64), 0)
	program, err := Program()
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, name := range []string{program + ".old", program + ".new"} {
		os.Remove(name)
	}
	if os.Remove(program) != nil { // this is probably the program itself, so it will disappear a moment after it ends
		if err := removeAfterExit(program); err != nil {
			moveLater(program)
		}
	}
	os.Remove(filepath.Dir(program))
	return errors.Join(errs...)
}

// removeAfterExit leaves a short Windows command that waits until this process ends. The path is fixed, from Program Files.
func removeAfterExit(program string) error {
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	command := exec.Command(filepath.Join(system, "cmd.exe"))
	command.Dir = system
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CmdLine: `cmd.exe /d /c "ping -n 4 127.0.0.1 >nul & del /f /q "` + program + `" & rmdir "` + filepath.Dir(program) + `""`}
	return command.Start()
}

type unknown struct{ table *[32]uintptr }

func (u *unknown) call(method int, arguments ...uintptr) error {
	code, _, _ := syscall.SyscallN(u.table[method], append([]uintptr{uintptr(unsafe.Pointer(u))}, arguments...)...)
	if int32(code) < 0 {
		return fmt.Errorf("Start menu shortcut, code %#x", uint32(code))
	}
	return nil
}

// shortcut makes a .lnk file through IShellLink.
func shortcut(path, target, note string) error {
	link := syscall.GUID{Data1: 0x00021401, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	shellLink := syscall.GUID{Data1: 0x000214f9, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	persist := syscall.GUID{Data1: 0x0000010b, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	const apartment, inProcess = 2, 1
	runtime.LockOSThread() // COM remembers on which thread it was turned on
	defer runtime.UnlockOSThread()
	ole32.NewProc("CoInitializeEx").Call(0, apartment)
	defer ole32.NewProc("CoUninitialize").Call()
	var object, file *unknown
	if code, _, _ := ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&link)), 0, inProcess, uintptr(unsafe.Pointer(&shellLink)), uintptr(unsafe.Pointer(&object))); int32(code) < 0 {
		return fmt.Errorf("Start menu shortcut, code %#x", uint32(code))
	}
	const release, queryInterface = 2, 0
	defer object.call(release)
	const setNote, setFolder, setTarget, save = 7, 9, 20, 6
	if err := errors.Join(object.call(setTarget, uintptr(unsafe.Pointer(wide(target)))), object.call(setNote, uintptr(unsafe.Pointer(wide(note)))),
		object.call(setFolder, uintptr(unsafe.Pointer(wide(filepath.Dir(target)))))); err != nil {
		return err
	}
	if err := object.call(queryInterface, uintptr(unsafe.Pointer(&persist)), uintptr(unsafe.Pointer(&file))); err != nil {
		return err
	}
	defer file.call(release)
	return file.call(save, uintptr(unsafe.Pointer(wide(path))), 1)
}

// AskRemove asks before uninstalling. `data` says whether to delete recordings and settings too.
func AskRemove() (goOn, data bool) {
	text := "Uninstall Blackbox?\n\nIts services and fan control will be removed too, and the fans go back to the BIOS. Settings changed in Tuning stay, unless you undo them first.\n\nYes: also delete Blackbox recordings and settings.\nNo: keep them for later."
	answer, _, _ := user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(wide(language.T(text)))), uintptr(unsafe.Pointer(wide("Blackbox"))), yesNoCancel|question|foreground)
	return answer != answerCancel && answer != 0, answer == answerYes
}
