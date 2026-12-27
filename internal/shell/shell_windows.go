package shell

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/language"
	"blackbox/internal/run"
	"blackbox/internal/winreg"
)

const (
	runPath = `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`
	runName = "Blackbox"
	oldName = "Czarna skrzynka" // the name up to version 0.3
	tooltip = "Blackbox is recording"

	iconID       = 1 // a resource in the exe file
	trayMessage  = 0x8000 + 1
	commandOpen  = 1
	commandStart = 2
	commandQuit  = 3

	wmDestroy     = 0x0002
	wmEndSession  = 0x0016
	wmLeftUp      = 0x0202
	wmRightUp     = 0x0205
	notifyAdd     = 0
	notifyDelete  = 2
	notifyMessage = 1
	notifyIcon    = 2
	notifyTip     = 4
	notifyChange  = 1
	notifyInfo    = 0x10
	infoOwnIcon   = 4
	balloonClick  = 0x0405
	menuChecked   = 0x8
	menuSeparator = 0x800
	trackReturn   = 0x0100
	trackRight    = 0x0002
	parentConsole = ^uintptr(0)
	accessDenied  = 5
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	registerClass     = user32.NewProc("RegisterClassExW")
	createWindow      = user32.NewProc("CreateWindowExW")
	defaultProcedure  = user32.NewProc("DefWindowProcW")
	getMessage        = user32.NewProc("GetMessageW")
	dispatchMessage   = user32.NewProc("DispatchMessageW")
	postQuitMessage   = user32.NewProc("PostQuitMessage")
	registerMessage   = user32.NewProc("RegisterWindowMessageW")
	loadImage         = user32.NewProc("LoadImageW")
	getMetrics        = user32.NewProc("GetSystemMetrics")
	createMenu        = user32.NewProc("CreatePopupMenu")
	appendMenu        = user32.NewProc("AppendMenuW")
	trackMenu         = user32.NewProc("TrackPopupMenu")
	destroyMenu       = user32.NewProc("DestroyMenu")
	getCursor         = user32.NewProc("GetCursorPos")
	setForeground     = user32.NewProc("SetForegroundWindow")
	shellExecute      = shell32.NewProc("ShellExecuteW")
	notify            = shell32.NewProc("Shell_NotifyIconW")
	getModule         = kernel32.NewProc("GetModuleHandleW")
	attachConsoleProc = kernel32.NewProc("AttachConsole")
)

func browsers() []string {
	var found []string
	for _, name := range []string{"msedge.exe", "chrome.exe", "brave.exe"} {
		for root, view := range map[syscall.Handle]uint32{winreg.User: winreg.View64, winreg.Machine: winreg.View64} {
			key, err := winreg.Open(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+name, view)
			if err != nil {
				continue
			}
			if path := key.Text(""); path != "" {
				found = append(found, path)
			}
			key.Close()
		}
	}
	return found
}

func openAnywhere(address string) error {
	_, err := run.Output("rundll32.exe", "url.dll,FileProtocolHandler", address)
	return err
}

// Directory is the place for recordings.
func Directory() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return "", errors.New("the system didn't give a folder for program data")
	}
	return filepath.Join(base, "Blackbox"), nil
}

// OldDirectory is the place for recordings from when the program was called Czarna skrzynka.
func OldDirectory() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), oldName) }

// AdoptAutostart changes the entry of the old version to the new one, but only if that one existed.
func AdoptAutostart() error {
	key, err := winreg.Open(winreg.User, runPath, winreg.View64)
	if err != nil {
		return nil
	}
	existed := key.Text(oldName) != ""
	key.Close()
	if !existed {
		return nil
	}
	return errors.Join(SetAutostart(true), winreg.SetUserText(runPath, oldName, ""))
}

// Elevate runs the same program with administrator rights. A person approves it in the system prompt,
// and a refusal comes back as ErrDeclined.
func Elevate(arguments ...string) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	code, _, _ := shellExecute.Call(0, uintptr(unsafe.Pointer(wide("runas"))), uintptr(unsafe.Pointer(wide(program))),
		uintptr(unsafe.Pointer(wide(strings.Join(arguments, " ")))), 0, 0)
	switch {
	case code > 32:
		return nil
	case code == accessDenied:
		return ErrDeclined
	}
	return fmt.Errorf("Windows didn't start the reading, code %d", code)
}

// execution is SHELLEXECUTEINFOW.
type execution struct {
	size, mask                        uint32
	window                            uintptr
	verb, file, parameters, directory *uint16
	show                              int32
	instance, list                    uintptr
	class                             *uint16
	key                               uintptr
	hot                               uint32
	icon                              uintptr
	process                           syscall.Handle
}

const (
	keepProcess = 0x40       // SEE_MASK_NOCLOSEPROCESS
	quietErrors = 0x400      // SEE_MASK_FLAG_NO_UI
	cancelled   = 1223       // ERROR_CANCELLED
	longestWork = 5 * 60_000 // in milliseconds
)

// ElevateAndWait is like Elevate, but comes back only when the work is done, and an unsuccessful one is an error.
func ElevateAndWait(arguments ...string) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	quoted := make([]string, len(arguments)) // a path may contain spaces
	for i, argument := range arguments {
		quoted[i] = syscall.EscapeArg(argument)
	}
	work := execution{mask: keepProcess | quietErrors, verb: wide("runas"), file: wide(program), parameters: wide(strings.Join(quoted, " "))}
	work.size = uint32(unsafe.Sizeof(work))
	if ok, _, failure := shell32.NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&work))); ok == 0 {
		if failure == syscall.Errno(cancelled) || failure == syscall.ERROR_ACCESS_DENIED {
			return ErrDeclined
		}
		return fmt.Errorf("Windows didn't start it: %w", failure)
	}
	if work.process == 0 {
		return errors.New("Windows didn't say how it ended")
	}
	defer syscall.CloseHandle(work.process)
	if event, err := syscall.WaitForSingleObject(work.process, longestWork); err != nil || event != syscall.WAIT_OBJECT_0 {
		return errors.New("it's taking too long")
	}
	var code uint32
	if err := syscall.GetExitCodeProcess(work.process, &code); err != nil {
		return err
	}
	if code != 0 {
		return errors.New("Windows didn't let the files be replaced. Close other Blackbox windows and try again")
	}
	return nil
}

// OpenPath shows a folder in File Explorer.
func OpenPath(path string) error {
	return exec.Command(filepath.Join(windowsDirectory(), "explorer.exe"), path).Start()
}

// OpenStartupSettings opens the system's startup list, because Blackbox doesn't change entries of all accounts.
func OpenStartupSettings() error { return openAnywhere("ms-settings:startupapps") }

// OpenWeb opens a page in the ordinary browser.
func OpenWeb(address string) error { return openAnywhere(address) }

// OpenDriverSite opens the page from which the driver can be installed by hand.
func OpenDriverSite() error { return openAnywhere("https://pawnio.eu/") }

// OpenApps opens the list of installed programs, from which the driver can be uninstalled.
func OpenApps() error { return openAnywhere("ms-settings:appsfeatures") }

// OpenScreen opens a Windows settings screen. The address has to come from a fixed list.
func OpenScreen(address string) error { return openAnywhere(address) }

func windowsDirectory() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		return root
	}
	return `C:\Windows`
}

func Autostart() bool {
	key, err := winreg.Open(winreg.User, runPath, winreg.View64)
	if err != nil {
		return false
	}
	defer key.Close()
	return key.Text(runName) == launch()
}

func SetAutostart(on bool) error {
	if on {
		return winreg.SetUserText(runPath, runName, launch())
	}
	return winreg.SetUserText(runPath, runName, "")
}

func launch() string {
	program, _ := os.Executable()
	return `"` + program + `" run`
}

// AttachConsole lets commands write to the terminal although the program is built without its own console.
func AttachConsole() {
	// Output redirected to a file or another program has to stay there.
	if kind, _ := syscall.GetFileType(syscall.Handle(os.Stdout.Fd())); kind == syscall.FILE_TYPE_DISK || kind == syscall.FILE_TYPE_PIPE {
		return
	}
	if attached, _, _ := attachConsoleProc.Call(parentConsole); attached == 0 {
		return
	}
	if output, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = output, output
	}
}

func Detach(command *exec.Cmd) {
	const detached = 0x00000008
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detached | syscall.CREATE_NEW_PROCESS_GROUP}
}

// AddToMenu isn't needed on Windows: the program has an icon next to the clock.
func AddToMenu([]byte) (string, error) {
	return "", errors.New("this command works only on Linux")
}

type windowClass struct {
	size, style                        uint32
	procedure                          uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	smallIcon                          uintptr
}

type notifyData struct {
	size               uint32
	window             uintptr
	id, flags, message uint32
	icon               uintptr
	tip                [128]uint16
	state, stateMask   uint32
	info               [256]uint16
	version            uint32
	infoTitle          [64]uint16
	infoFlags          uint32
	guid               [16]byte
	balloon            uintptr
}

// balloon remembers where to send notifications and what to do after a click on the last one.
var balloon struct {
	sync.Mutex
	window uintptr
	icon   uintptr
	open   func()
}

const trayWait = 10 * time.Second // a notification may come before the icon is made

// Notify shows a system notification. `open` runs after a click.
func Notify(title, text string, open func()) {
	for deadline := time.Now().Add(trayWait); ; time.Sleep(200 * time.Millisecond) {
		balloon.Lock()
		if balloon.window != 0 {
			break
		}
		balloon.Unlock()
		if time.Now().After(deadline) {
			return
		}
	}
	defer balloon.Unlock()
	balloon.open = open
	title, text = language.T(title), language.T(text)
	data := notifyData{window: balloon.window, id: 1, flags: notifyInfo, infoFlags: infoOwnIcon, icon: balloon.icon}
	data.size = uint32(unsafe.Sizeof(data))
	copy(data.infoTitle[:len(data.infoTitle)-1], syscall.StringToUTF16(title))
	copy(data.info[:len(data.info)-1], syscall.StringToUTF16(text))
	notify.Call(notifyChange, uintptr(unsafe.Pointer(&data)))
}

type message struct {
	window     uintptr
	id         uint32
	wide, long uintptr
	time       uint32
	x, y       int32
	private    uint32
}

// Run shows the icon next to the clock and works until "Quit" is chosen.
func Run(tray Tray) {
	runtime.LockOSThread() // a window belongs to the thread that created it
	instance, _, _ := getModule.Call(0)
	width, _, _ := getMetrics.Call(49)
	height, _, _ := getMetrics.Call(50)
	icon, _, _ := loadImage.Call(instance, iconID, 1, width, height, 0)
	explorerRestarted, _, _ := registerMessage.Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))

	data := notifyData{id: 1, flags: notifyMessage | notifyIcon | notifyTip, message: trayMessage, icon: icon}
	data.size = uint32(unsafe.Sizeof(data))
	copy(data.tip[:], syscall.StringToUTF16(tooltip))
	show := func(action uintptr) { notify.Call(action, uintptr(unsafe.Pointer(&data))) }

	procedure := func(window uintptr, id uint32, wideParameter, longParameter uintptr) uintptr {
		switch {
		case id == trayMessage && uint32(longParameter) == wmLeftUp:
			go tray.Open()
		case id == trayMessage && uint32(longParameter) == wmRightUp:
			menu(window, tray)
		case id == trayMessage && uint32(longParameter) == balloonClick:
			balloon.Lock()
			if balloon.open != nil {
				go balloon.open()
			}
			balloon.Unlock()
		case id == uint32(explorerRestarted) && id != 0:
			show(notifyAdd)
		case id == wmEndSession && wideParameter != 0, id == wmDestroy:
			show(notifyDelete)
			tray.Quit()
			postQuitMessage.Call(0)
		default:
			result, _, _ := defaultProcedure.Call(window, uintptr(id), wideParameter, longParameter)
			return result
		}
		return 0
	}
	class := windowClass{procedure: syscall.NewCallback(procedure), instance: instance, name: wide("BlackboxTray")}
	class.size = uint32(unsafe.Sizeof(class))
	registerClass.Call(uintptr(unsafe.Pointer(&class)))
	data.window, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(class.name)), uintptr(unsafe.Pointer(wide(runName))),
		0, 0, 0, 0, 0, 0, 0, instance, 0)
	show(notifyAdd)
	balloon.Lock()
	balloon.window, balloon.icon = data.window, icon
	balloon.Unlock()

	var next message
	for {
		if more, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&next)), 0, 0, 0); int32(more) <= 0 {
			show(notifyDelete)
			return
		}
		dispatchMessage.Call(uintptr(unsafe.Pointer(&next)))
	}
}

func menu(window uintptr, tray Tray) {
	list, _, _ := createMenu.Call()
	defer destroyMenu.Call(list)
	add := func(flags, id uintptr, text string) {
		appendMenu.Call(list, flags, id, uintptr(unsafe.Pointer(wide(language.T(text)))))
	}
	var checked uintptr
	if tray.Autostart() {
		checked = menuChecked
	}
	add(0, commandOpen, "Open")
	add(checked, commandStart, "Start with Windows")
	add(menuSeparator, 0, "")
	add(0, commandQuit, "Stop recording")

	var cursor struct{ x, y int32 }
	getCursor.Call(uintptr(unsafe.Pointer(&cursor)))
	setForeground.Call(window) // without this the menu doesn't close after a click next to it
	chosen, _, _ := trackMenu.Call(list, trackReturn|trackRight, uintptr(cursor.x), uintptr(cursor.y), 0, window, 0)
	switch chosen {
	case commandOpen:
		go tray.Open()
	case commandStart:
		tray.SetAutostart(checked == 0)
	case commandQuit:
		user32.NewProc("DestroyWindow").Call(window)
	}
}

func wide(text string) *uint16 {
	pointer, _ := syscall.UTF16PtrFromString(text)
	return pointer
}

// MoveAutostart points autostart to this program if it was on for another Blackbox file.
func MoveAutostart() error {
	key, err := winreg.Open(winreg.User, runPath, winreg.View64)
	if err != nil {
		return nil
	}
	now := key.Text(runName)
	key.Close()
	if now == "" || now == launch() {
		return nil
	}
	return SetAutostart(true)
}
