// Package pawn rozmawia ze sterownikiem PawnIO.
//
// PawnIO doesn't give access to the whole hardware. It runs small modules signed by the author of the driver,
// and each of them knows only its own registers. The .bin files in the modules folder are those modules, without any changes.
package pawn

import (
	"embed"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/probe"
	"blackbox/internal/winreg"
)

//go:embed modules/*.bin
var modules embed.FS

const (
	device        = `\\?\GLOBALROOT\Device\PawnIO`
	uninstall     = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\PawnIO`
	deviceType    = 41394 << 16
	loadModule    = deviceType | 0x821<<2
	runFunction   = deviceType | 0x841<<2
	nameLength    = 32
	shareAll      = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	busWait       = 200 * time.Millisecond
	waitDone      = 0
	waitAbandoned = 0x80
	// Other monitoring programs use the same names, and thanks to that they don't get in each other's way.
	everyone = "D:(A;;GA;;;WD)"
)

var (
	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	advapi32     = syscall.NewLazyDLL("advapi32.dll")
	createMutex  = kernel32.NewProc("CreateMutexW")
	releaseMutex = kernel32.NewProc("ReleaseMutex")
	describe     = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
)

// Version gives the version of the installed driver or empty text.
func Version() string {
	for _, view := range []uint32{winreg.View64, winreg.View32} {
		if key, err := winreg.Open(winreg.Machine, uninstall, view); err == nil {
			version := key.Text("DisplayVersion")
			key.Close()
			if version != "" {
				return version
			}
		}
	}
	return ""
}

// module is one loaded module. Each has its own connection to the driver.
type module struct{ handle syscall.Handle }

func load(name string) (*module, error) {
	code, err := modules.ReadFile("modules/" + name)
	if err != nil {
		return nil, err
	}
	path, _ := syscall.UTF16PtrFromString(device)
	handle, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, shareAll, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("the PawnIO driver isn't responding: %w", err)
	}
	var size uint32
	if err := syscall.DeviceIoControl(handle, loadModule, &code[0], uint32(len(code)), nil, 0, &size, nil); err != nil {
		syscall.CloseHandle(handle)
		return nil, fmt.Errorf("module %s: %w", name, err)
	}
	return &module{handle}, nil
}

func (m *module) call(function string, results int, arguments ...uint64) (uint64, error) {
	if m == nil {
		return 0, errors.New("the module isn't loaded")
	}
	question := make([]byte, nameLength, nameLength+8*len(arguments))
	copy(question[:nameLength-1], function)
	for _, argument := range arguments {
		question = binary.LittleEndian.AppendUint64(question, argument)
	}
	var answer uint64
	var size uint32
	var place *byte
	if results > 0 {
		place = (*byte)(unsafe.Pointer(&answer))
	}
	err := syscall.DeviceIoControl(m.handle, runFunction, &question[0], uint32(len(question)), place, uint32(8*results), &size, nil)
	if err == nil && size != uint32(8*results) {
		err = errors.New("incomplete response from the driver")
	}
	return answer, err
}

// Driver satisfies probe.Hardware.
type Driver struct {
	processor, board *module
	amd              bool
	mutexes          map[probe.Bus]uintptr
}

// Open loads the modules for this processor and for the board. It is enough that one of them works.
func Open(vendor string) (*Driver, error) {
	driver := &Driver{amd: vendor == "AuthenticAMD", mutexes: map[probe.Bus]uintptr{}}
	name := "IntelMSR.bin"
	if driver.amd {
		name = "AMDFamily17.bin"
	}
	var errProcessor, errBoard error
	driver.processor, errProcessor = load(name)
	driver.board, errBoard = load("LpcIO.bin")
	if driver.processor == nil && driver.board == nil {
		return nil, errors.Join(errProcessor, errBoard)
	}
	for bus, name := range map[probe.Bus]string{probe.ISA: `Global\Access_ISABUS.HTP.Method`, probe.PCI: `Global\Access_PCI`} {
		mutex, err := openMutex(name)
		if err != nil {
			driver.Close()
			return nil, err
		}
		driver.mutexes[bus] = mutex
	}
	return driver, nil
}

func (d *Driver) Close() {
	for _, module := range []*module{d.processor, d.board} {
		if module != nil {
			syscall.CloseHandle(module.handle)
		}
	}
	for _, mutex := range d.mutexes {
		syscall.CloseHandle(syscall.Handle(mutex))
	}
}

func openMutex(name string) (uintptr, error) {
	attributes, free, err := Security(everyone)
	if err != nil {
		return 0, err
	}
	defer free()
	text, _ := syscall.UTF16PtrFromString(name)
	mutex, _, err := createMutex.Call(uintptr(unsafe.Pointer(attributes)), 0, uintptr(unsafe.Pointer(text)))
	if mutex == 0 {
		return 0, err
	}
	return mutex, nil
}

// Security turns SDDL permissions into the form Windows expects.
func Security(sddl string) (*syscall.SecurityAttributes, func(), error) {
	text, _ := syscall.UTF16PtrFromString(sddl)
	var descriptor uintptr
	if ok, _, err := describe.Call(uintptr(unsafe.Pointer(text)), 1, uintptr(unsafe.Pointer(&descriptor)), 0); ok == 0 {
		return nil, nil, err
	}
	attributes := &syscall.SecurityAttributes{SecurityDescriptor: descriptor}
	attributes.Length = uint32(unsafe.Sizeof(*attributes))
	return attributes, func() { syscall.LocalFree(syscall.Handle(descriptor)) }, nil
}

func (d *Driver) Exclusive(bus probe.Bus, do func()) bool {
	runtime.LockOSThread() // a Windows mutex belongs to the thread that took it
	defer runtime.UnlockOSThread()
	mutex := d.mutexes[bus]
	if got, _ := syscall.WaitForSingleObject(syscall.Handle(mutex), uint32(busWait.Milliseconds())); got != waitDone && got != waitAbandoned {
		return false
	}
	defer releaseMutex.Call(mutex)
	do()
	return true
}

func (d *Driver) Slot(slot int) error {
	_, err := d.board.call("ioctl_select_slot", 0, uint64(slot))
	return err
}

func (d *Driver) Allow() error {
	_, err := d.board.call("ioctl_find_bars", 0)
	return err
}

func (d *Driver) In(port uint16) (byte, error) {
	value, err := d.board.call("ioctl_pio_inb", 1, uint64(port))
	return byte(value), err
}

func (d *Driver) Out(port uint16, value byte) error {
	_, err := d.board.call("ioctl_pio_outb", 0, uint64(port), uint64(value))
	return err
}

func (d *Driver) MSR(register uint32) (uint64, error) {
	return d.processor.call("ioctl_read_msr", 1, uint64(register))
}

func (d *Driver) SMN(address uint32) (uint32, error) {
	if !d.amd {
		return 0, errors.New("this processor has no SMN")
	}
	value, err := d.processor.call("ioctl_read_smn", 1, uint64(address))
	return uint32(value), err
}
