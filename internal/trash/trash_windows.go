// Package trash przenosi pliki do kosza systemu, skąd da się je przywrócić.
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

// operation to SHFILEOPSTRUCTW.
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
	warnOnDelete = 0x4000 // pyta, gdy plik jest za duży na kosz i zniknąłby na zawsze
)

// Put przenosi plik albo folder do kosza. Gdy potrzebny jest administrator, Windows sam zapyta.
func Put(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("potrzebna jest pełna ścieżka")
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	wide, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	wide = append(wide, 0) // lista ścieżek kończy się dwoma zerami
	request := operation{what: remove, from: &wide[0], flags: allowUndo | noConfirm | silent | noErrorUI | warnOnDelete}
	code, _, _ := fileOperation.Call(uintptr(unsafe.Pointer(&request)))
	if code != 0 {
		return fmt.Errorf("%s: kosz odmówił, kod %#x", filepath.Base(path), code)
	}
	if request.aborted != 0 {
		return errors.New("przerwane")
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s: część plików jest w użyciu albo wymaga administratora", filepath.Base(path))
	}
	return nil
}
