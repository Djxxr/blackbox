// Package service sets up, starts and removes Blackbox's services on Windows. Each one is in Program Files, where only the administrator can write.
package service

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/winreg"
)

// Definition describes one service.
type Definition struct {
	Name, Title, Note string
	Program           string   // file name in Program Files\\Blackbox
	Command           string   // what the service starts the program with
	Key               string   // a place in HKLM for the state of the service, disappears together with it
	Privileges        []string // needed beyond walking through folders and shared memory
	Delayed           bool     // starts a moment after Windows, so as not to make booting longer
}

type Status string

const (
	Missing Status = "missing"
	Stopped Status = "stopped"
	Running Status = "running"
)

const (
	folderName = "Blackbox"

	managerConnect = 0x0001
	managerCreate  = 0x0002
	serviceAll     = 0xf01ff
	queryStatus    = 0x0004
	ownProcess     = 0x10
	automatic      = 2
	logErrors      = 1
	controlStop    = 1
	noService      = 1060
	alreadyRunning = 1056
	invalidLevel   = 124 // only Wine answers this way

	infoDescription = 1
	infoDelayed     = 3
	infoPrivileges  = 6

	stateStopped = 1
	stateRunning = 4
	stopLimit    = 15 * time.Second

	programFiles = 0x26 // CSIDL_PROGRAM_FILES

	stateStarting  = 2
	stateStopping  = 3
	acceptStop     = 1
	acceptShutdown = 4
	acceptPower    = 0x40
	controlAsk     = 4
	controlDown    = 5
	controlPower   = 13
	powerSuspend   = 4
	powerResume    = 0x12
)

var (
	advapi32       = syscall.NewLazyDLL("advapi32.dll")
	shell32        = syscall.NewLazyDLL("shell32.dll")
	openManager    = advapi32.NewProc("OpenSCManagerW")
	createService  = advapi32.NewProc("CreateServiceW")
	openService    = advapi32.NewProc("OpenServiceW")
	deleteService  = advapi32.NewProc("DeleteService")
	startService   = advapi32.NewProc("StartServiceW")
	controlService = advapi32.NewProc("ControlService")
	queryService   = advapi32.NewProc("QueryServiceStatus")
	configService  = advapi32.NewProc("ChangeServiceConfig2W")
	closeService   = advapi32.NewProc("CloseServiceHandle")
	createKey      = advapi32.NewProc("RegCreateKeyExW")
	setValue       = advapi32.NewProc("RegSetValueExW")
	deleteValue    = advapi32.NewProc("RegDeleteValueW")
	deleteKey      = advapi32.NewProc("RegDeleteKeyExW")
	flushKey       = advapi32.NewProc("RegFlushKey")
	folderPath     = shell32.NewProc("SHGetFolderPathW")
	dispatch       = advapi32.NewProc("StartServiceCtrlDispatcherW")
	registerPanel  = advapi32.NewProc("RegisterServiceCtrlHandlerExW")
	setStatus      = advapi32.NewProc("SetServiceStatus")
)

func wide(text string) *uint16 {
	pointer, _ := syscall.UTF16PtrFromString(text)
	return pointer
}

// serviceState is SERVICE_STATUS.
type serviceState struct {
	kind, state, accepts, exitCode, ownCode, checkpoint, hint uint32
}

// Status says whether the service exists and whether it is running.
func (d Definition) Status() Status {
	manager, _, _ := openManager.Call(0, 0, managerConnect)
	if manager == 0 {
		return Missing
	}
	defer closeService.Call(manager)
	service, _, _ := openService.Call(manager, uintptr(unsafe.Pointer(wide(d.Name))), queryStatus)
	if service == 0 {
		return Missing
	}
	defer closeService.Call(service)
	if stateOf(service) == stateRunning {
		return Running
	}
	return Stopped
}

func stateOf(service uintptr) uint32 {
	var status serviceState
	queryService.Call(service, uintptr(unsafe.Pointer(&status)))
	return status.state
}

// Folder is in Program Files, where only the administrator can write. The service can't run
// from the user's folder, because then any program could swap it and get its rights.
func Folder() (string, error) {
	var path [syscall.MAX_PATH]uint16
	if code, _, _ := folderPath.Call(0, programFiles, 0, 0, uintptr(unsafe.Pointer(&path[0]))); code != 0 {
		return "", fmt.Errorf("Windows didn't give the Program Files folder, code %#x", code)
	}
	return filepath.Join(syscall.UTF16ToString(path[:]), folderName), nil
}

// Install sets up the service, or replaces its program and starts it. The other arguments go to its command line.
func (d Definition) Install() error {
	if err := d.Stop(); err != nil {
		return err
	}
	directory, err := Folder()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	program := filepath.Join(directory, d.Program)
	if err := copySelf(program); err != nil {
		return err
	}

	manager, _, err := openManager.Call(0, 0, managerConnect|managerCreate)
	if manager == 0 {
		return fmt.Errorf("service manager: %w", err)
	}
	defer closeService.Call(manager)
	service, _, _ := openService.Call(manager, uintptr(unsafe.Pointer(wide(d.Name))), serviceAll)
	if service == 0 {
		service, _, err = createService.Call(manager, uintptr(unsafe.Pointer(wide(d.Name))), uintptr(unsafe.Pointer(wide(d.Title))),
			serviceAll, ownProcess, automatic, logErrors, uintptr(unsafe.Pointer(wide(`"`+program+`" `+d.Command))), 0, 0, 0, 0, 0)
		if service == 0 {
			return fmt.Errorf("the service couldn't be added: %w", err)
		}
	}
	defer closeService.Call(service)

	note := wide(d.Note)
	configService.Call(service, infoDescription, uintptr(unsafe.Pointer(&note)))
	delayed := uint32(0)
	if d.Delayed {
		delayed = 1
	}
	configService.Call(service, infoDelayed, uintptr(unsafe.Pointer(&delayed)))
	// Of all the privileges of the system account two are left, walking through folders and shared memory, and those the service names itself.
	var privileges []uint16
	for _, name := range append([]string{"SeChangeNotifyPrivilege", "SeCreateGlobalPrivilege"}, d.Privileges...) {
		privileges = append(privileges, syscall.StringToUTF16(name)...)
	}
	privileges = append(privileges, 0)
	list := &privileges[0]
	if ok, _, err := configService.Call(service, infoPrivileges, uintptr(unsafe.Pointer(&list))); ok == 0 && !errors.Is(err, syscall.Errno(invalidLevel)) {
		deleteService.Call(service) // it has no right to work with full privileges
		return fmt.Errorf("the service's permissions couldn't be limited: %w", err)
	}
	return start(service)
}

func copySelf(target string) error {
	own, err := os.Executable()
	if err != nil {
		return err
	}
	source, err := os.Open(own)
	if err != nil {
		return err
	}
	defer source.Close()
	copied, err := os.Create(target)
	if err != nil {
		return err
	}
	_, err = io.Copy(copied, source)
	return errors.Join(err, copied.Close())
}

func start(service uintptr) error {
	if ok, _, err := startService.Call(service, 0, 0); ok == 0 && !errors.Is(err, syscall.Errno(alreadyRunning)) {
		return fmt.Errorf("the service didn't start: %w", err)
	}
	return nil
}

// with opens an existing service. When there isn't one, there is nothing to do either.
func (d Definition) with(do func(service uintptr) error) error {
	manager, _, err := openManager.Call(0, 0, managerConnect)
	if manager == 0 {
		return fmt.Errorf("service manager: %w", err)
	}
	defer closeService.Call(manager)
	service, _, err := openService.Call(manager, uintptr(unsafe.Pointer(wide(d.Name))), serviceAll)
	if service == 0 {
		if errors.Is(err, syscall.Errno(noService)) {
			return nil
		}
		return fmt.Errorf("service: %w", err)
	}
	defer closeService.Call(service)
	return do(service)
}

func (d Definition) Start() error { return d.with(start) }

func (d Definition) Stop() error {
	return d.with(func(service uintptr) error {
		if stateOf(service) == stateStopped {
			return nil
		}
		var status serviceState
		controlService.Call(service, controlStop, uintptr(unsafe.Pointer(&status)))
		for deadline := time.Now().Add(stopLimit); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if stateOf(service) == stateStopped {
				return nil
			}
		}
		return errors.New("the service won't stop")
	})
}

// Remove removes the service, its file and saved state.
func (d Definition) Remove() error {
	if err := d.Stop(); err != nil {
		return err
	}
	err := d.with(func(service uintptr) error {
		if ok, _, err := deleteService.Call(service); ok == 0 {
			return fmt.Errorf("the service couldn't be removed: %w", err)
		}
		return nil
	})
	directory, failure := Folder()
	if err = errors.Join(err, failure); err != nil {
		return err
	}
	// A stopped process needs a moment to let go of its file.
	program := filepath.Join(directory, d.Program)
	for range 20 {
		if err = os.Remove(program); err == nil || errors.Is(err, os.ErrNotExist) {
			err = nil
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	os.Remove(directory) // only an empty one will disappear
	deleteKey.Call(uintptr(winreg.Machine), uintptr(unsafe.Pointer(wide(d.Key))), uintptr(winreg.View64), 0)
	return err
}

func (d Definition) openState(change func(key syscall.Handle)) {
	var key syscall.Handle
	code, _, _ := createKey.Call(uintptr(winreg.Machine), uintptr(unsafe.Pointer(wide(d.Key))), 0, 0, 0,
		uintptr(syscall.KEY_READ|syscall.KEY_WRITE|winreg.View64), 0, uintptr(unsafe.Pointer(&key)), 0)
	if code == 0 {
		change(key)
		syscall.RegCloseKey(key)
	}
}

// Remember writes a word to the registry that will survive a sudden power-off.
func (d Definition) Remember(name, text string) {
	d.openState(func(key syscall.Handle) {
		data := syscall.StringToUTF16(text)
		setValue.Call(uintptr(key), uintptr(unsafe.Pointer(wide(name))), 0, syscall.REG_SZ, uintptr(unsafe.Pointer(&data[0])), uintptr(2*len(data)))
		flushKey.Call(uintptr(key)) // the entry has to survive a sudden power-off
	})
}

func (d Definition) Forget(name string) {
	d.openState(func(key syscall.Handle) {
		deleteValue.Call(uintptr(key), uintptr(unsafe.Pointer(wide(name))))
		flushKey.Call(uintptr(key))
	})
}

func (d Definition) Remembered(name string) string {
	key, err := winreg.Open(winreg.Machine, d.Key, winreg.View64)
	if err != nil {
		return ""
	}
	defer key.Close()
	return key.Text(name)
}

// Events is what Windows tells the service about.
type Events struct {
	Sleep func() // before sleep; Windows waits until it returns
	Wake  func()
}

// Serve runs the service. `work` works until the channel is closed, and the service ends only after it returns.
func Serve(d Definition, events Events, work func(stop <-chan struct{}) error, failed func(error)) error {
	stopping := make(chan struct{})
	stopOnce := sync.OnceFunc(func() { close(stopping) })
	var panel uintptr
	report := func(state uint32) {
		status := serviceState{kind: ownProcess, state: state}
		if state == stateRunning {
			status.accepts = acceptStop | acceptShutdown
			if events.Sleep != nil {
				status.accepts |= acceptPower
			}
		} else if state != stateStopped {
			status.hint = 10_000
		}
		setStatus.Call(panel, uintptr(unsafe.Pointer(&status)))
	}
	handler := syscall.NewCallback(func(control, event, _, _ uintptr) uintptr {
		switch {
		case control == controlStop || control == controlDown:
			report(stateStopping)
			stopOnce()
		case control == controlPower && event == powerSuspend && events.Sleep != nil:
			events.Sleep()
		case control == controlPower && event == powerResume && events.Wake != nil:
			go events.Wake()
		}
		return 0
	})
	name := wide(d.Name)
	body := syscall.NewCallback(func(_, _ uintptr) uintptr {
		panel, _, _ = registerPanel.Call(uintptr(unsafe.Pointer(name)), handler, 0)
		report(stateRunning)
		if err := work(stopping); err != nil {
			failed(err)
		}
		report(stateStopped)
		return 0
	})
	table := [2]struct {
		name *uint16
		work uintptr
	}{{name, body}}
	runtime.LockOSThread()
	if ok, _, err := dispatch.Call(uintptr(unsafe.Pointer(&table[0]))); ok == 0 {
		return fmt.Errorf("only Windows runs this command: %w", err)
	}
	return nil
}
