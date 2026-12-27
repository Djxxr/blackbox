// Package trash moves files to the system's bin, from where they can be restored.
package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var fileOperation = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

// operation is SHFILEOPSTRUCTW.
type operation struct {
	window   uintptr
	what     uint32
	from, to *uint16
	flags    uint16
	aborted  int32
	names    uintptr
	progress *uint16
}

const (
	remove       = 3
	allowUndo    = 0x40
	noConfirm    = 0x10
	silent       = 0x04
	noErrorUI    = 0x400
	warnOnDelete = 0x4000 // asks when a file is too large for the bin and would disappear forever
)

// Put moves a file or folder to the bin. When an administrator is needed, Windows asks by itself.
func Put(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("a full path is needed")
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	wide, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	wide = append(wide, 0) // the list of paths ends with two zeros
	request := operation{what: remove, from: &wide[0], flags: allowUndo | noConfirm | silent | noErrorUI | warnOnDelete}
	code, _, _ := fileOperation.Call(uintptr(unsafe.Pointer(&request)))
	if code != 0 {
		return fmt.Errorf("%s: the bin refused, code %#x", filepath.Base(path), code)
	}
	if request.aborted != 0 {
		return errors.New("interrupted")
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s: some of the files are in use or need an administrator", filepath.Base(path))
	}
	return nil
}
