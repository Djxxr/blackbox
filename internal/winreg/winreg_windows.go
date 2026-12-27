// Package winreg czyta rejestr Windowsa. Zapisuje tylko w gałęzi zalogowanego użytkownika
// i tylko w sprawie autostartu: własny wpis oraz włączanie i wyłączanie pozostałych.
package winreg

import (
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	Machine = syscall.Handle(syscall.HKEY_LOCAL_MACHINE)
	User    = syscall.Handle(syscall.HKEY_CURRENT_USER)

	// Dwa widoki rejestru: programy 64- i 32-bitowe mają osobne wpisy.
	View64 = 0x0100
	View32 = 0x0200

	moreData = syscall.Errno(234)
)

var (
	advapi32    = syscall.NewLazyDLL("advapi32.dll")
	enumValue   = advapi32.NewProc("RegEnumValueW")
	setValue    = advapi32.NewProc("RegSetValueExW")
	deleteValue = advapi32.NewProc("RegDeleteValueW")
	createKey   = advapi32.NewProc("RegCreateKeyExW")
)

type Key struct{ handle syscall.Handle }

func Open(root syscall.Handle, path string, view uint32) (Key, error) {
	return open(root, path, syscall.KEY_READ|view)
}

func open(root syscall.Handle, path string, access uint32) (Key, error) {
	text, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return Key{}, err
	}
	var key Key
	return key, syscall.RegOpenKeyEx(root, text, 0, access, &key.handle)
}

func (k Key) Close() { syscall.RegCloseKey(k.handle) }

// Keys zwraca nazwy podkluczy.
func (k Key) Keys() []string {
	var names []string
	for i := uint32(0); ; i++ {
		var name [256]uint16
		size := uint32(len(name))
		if err := syscall.RegEnumKeyEx(k.handle, i, &name[0], &size, nil, nil, nil, nil); err != nil {
			return names
		}
		names = append(names, syscall.UTF16ToString(name[:size]))
	}
}

// Each otwiera po kolei każdy podklucz, do którego jest dostęp.
func (k Key) Each(view uint32, visit func(name string, sub Key)) {
	for _, name := range k.Keys() {
		if sub, err := Open(k.handle, name, view); err == nil {
			visit(name, sub)
			sub.Close()
		}
	}
}

// Values zwraca wszystkie wartości tekstowe klucza.
func (k Key) Values() map[string]string {
	values := map[string]string{}
	for i := 0; ; i++ {
		var name [16384]uint16
		size := uint32(len(name))
		code, _, _ := enumValue.Call(uintptr(k.handle), uintptr(i),
			uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&size)), 0, 0, 0, 0)
		if code != 0 && syscall.Errno(code) != moreData {
			return values
		}
		key := syscall.UTF16ToString(name[:size])
		values[key] = k.Text(key)
	}
}

func (k Key) raw(name string) ([]byte, uint32) {
	text, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, 0
	}
	var kind, size uint32
	if syscall.RegQueryValueEx(k.handle, text, nil, &kind, nil, &size) != nil || size == 0 {
		return nil, 0
	}
	data := make([]byte, size)
	if syscall.RegQueryValueEx(k.handle, text, nil, &kind, &data[0], &size) != nil {
		return nil, 0
	}
	return data[:min(int(size), len(data))], kind
}

// Text zwraca wartość tekstową. Listy łączy średnikami.
func (k Key) Text(name string) string {
	data, kind := k.raw(name)
	if kind != syscall.REG_SZ && kind != syscall.REG_EXPAND_SZ && kind != syscall.REG_MULTI_SZ {
		return ""
	}
	wide := make([]uint16, len(data)/2)
	for i := range wide {
		wide[i] = uint16(data[2*i]) | uint16(data[2*i+1])<<8
	}
	text := strings.TrimRight(string(utf16.Decode(wide)), "\x00")
	if kind == syscall.REG_MULTI_SZ {
		return strings.ReplaceAll(text, "\x00", "; ")
	}
	text, _, _ = strings.Cut(text, "\x00")
	return strings.TrimSpace(text)
}

func (k Key) Number(name string) (uint32, bool) {
	data, kind := k.raw(name)
	if kind != syscall.REG_DWORD || len(data) < 4 {
		return 0, false
	}
	return uint32(data[0]) | uint32(data[1])<<8 | uint32(data[2])<<16 | uint32(data[3])<<24, true
}

func (k Key) Bytes(name string) []byte {
	data, _ := k.raw(name)
	return data
}

// Written mówi, kiedy ostatnio zmieniono klucz.
func (k Key) Written() time.Time {
	var written syscall.Filetime
	if syscall.RegQueryInfoKey(k.handle, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, &written) != nil {
		return time.Time{}
	}
	return time.Unix(0, written.Nanoseconds())
}

// SetUserBytes zapisuje wartość binarną w gałęzi zalogowanego użytkownika i w razie potrzeby tworzy klucz.
func SetUserBytes(path, name string, value []byte) error {
	text, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	label, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	var handle syscall.Handle
	code, _, _ := createKey.Call(uintptr(User), uintptr(unsafe.Pointer(text)), 0, 0, 0, syscall.KEY_SET_VALUE, 0, uintptr(unsafe.Pointer(&handle)), 0)
	if code != 0 {
		return syscall.Errno(code)
	}
	defer syscall.RegCloseKey(handle)
	code, _, _ = setValue.Call(uintptr(handle), uintptr(unsafe.Pointer(label)), 0, syscall.REG_BINARY, uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)))
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

// SetUserText zapisuje wartość tekstową w gałęzi zalogowanego użytkownika, a pusta ją usuwa.
func SetUserText(path, name, text string) error {
	key, err := open(User, path, syscall.KEY_SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	label, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	var code uintptr
	if text == "" {
		code, _, _ = deleteValue.Call(uintptr(key.handle), uintptr(unsafe.Pointer(label)))
		if syscall.Errno(code) == syscall.ERROR_FILE_NOT_FOUND {
			return nil
		}
	} else {
		value, err := syscall.UTF16FromString(text)
		if err != nil {
			return err
		}
		code, _, _ = setValue.Call(uintptr(key.handle), uintptr(unsafe.Pointer(label)), 0,
			syscall.REG_SZ, uintptr(unsafe.Pointer(&value[0])), uintptr(2*len(value)))
	}
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

// SetNumber zapisuje liczbę i w razie potrzeby tworzy klucz.
func SetNumber(root syscall.Handle, path, name string, value uint32) error {
	return write(root, path, name, syscall.REG_DWORD, []byte{byte(value), byte(value >> 8), byte(value >> 16), byte(value >> 24)})
}

// SetText zapisuje tekst i w razie potrzeby tworzy klucz.
func SetText(root syscall.Handle, path, name, text string) error {
	wide, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}
	return write(root, path, name, syscall.REG_SZ, unsafe.Slice((*byte)(unsafe.Pointer(&wide[0])), 2*len(wide)))
}

func write(root syscall.Handle, path, name string, kind uintptr, data []byte) error {
	text, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	label, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	var handle syscall.Handle
	code, _, _ := createKey.Call(uintptr(root), uintptr(unsafe.Pointer(text)), 0, 0, 0, uintptr(syscall.KEY_SET_VALUE|View64), 0, uintptr(unsafe.Pointer(&handle)), 0)
	if code != 0 {
		return syscall.Errno(code)
	}
	defer syscall.RegCloseKey(handle)
	if code, _, _ = setValue.Call(uintptr(handle), uintptr(unsafe.Pointer(label)), 0, kind, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data))); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

// DeleteValue usuwa jedną wartość. Brak wartości albo klucza to też dobry wynik.
func DeleteValue(root syscall.Handle, path, name string) error {
	key, err := open(root, path, syscall.KEY_SET_VALUE|View64)
	if err != nil {
		if err == syscall.ERROR_FILE_NOT_FOUND {
			return nil
		}
		return err
	}
	defer key.Close()
	label, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	if code, _, _ := deleteValue.Call(uintptr(key.handle), uintptr(unsafe.Pointer(label))); code != 0 && syscall.Errno(code) != syscall.ERROR_FILE_NOT_FOUND {
		return syscall.Errno(code)
	}
	return nil
}
