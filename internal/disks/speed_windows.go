package disks

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	noBuffering  = 0x20000000
	writeThrough = 0x80000000
	temporary    = 0x100
	createAlways = 2
)

func openDirect(path string) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, createAlways, temporary|noBuffering|writeThrough, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}

func freeSpace(directory string) (int64, error) {
	name, err := syscall.UTF16PtrFromString(directory)
	if err != nil {
		return 0, err
	}
	var free int64
	if ok, _, err := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&free)), 0, 0); ok == 0 {
		return 0, err
	}
	return free, nil
}
