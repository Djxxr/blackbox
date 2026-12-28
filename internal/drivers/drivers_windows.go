package drivers

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"blackbox/internal/winreg"
)

const (
	presentOnly = 0x02
	allClasses  = 0x04

	aboutDescription = 0x00
	aboutClass       = 0x07
	aboutDriver      = 0x09
	aboutName        = 0x0c

	withoutWindow = 1
	noMoreItems   = 259
	classKey      = `SYSTEM\CurrentControlSet\Control\Class\`
)

var (
	setupapi  = syscall.NewLazyDLL("setupapi.dll")
	newdev    = syscall.NewLazyDLL("newdev.dll")
	listAll   = setupapi.NewProc("SetupDiGetClassDevsW")
	listNext  = setupapi.NewProc("SetupDiEnumDeviceInfo")
	listAbout = setupapi.NewProc("SetupDiGetDeviceRegistryPropertyW")
	listEnd   = setupapi.NewProc("SetupDiDestroyDeviceInfoList")
	goBack    = newdev.NewProc("DiRollbackDriver")
)

type deviceInfo struct {
	size     uint32
	class    syscall.GUID
	instance uint32
	reserved uintptr
}

func each(do func(list uintptr, info *deviceInfo, device Device) bool) {
	list, _, _ := listAll.Call(0, 0, 0, presentOnly|allClasses)
	if list == 0 || list == ^uintptr(0) {
		return
	}
	defer listEnd.Call(list)
	for i := uintptr(0); ; i++ {
		info := deviceInfo{}
		info.size = uint32(unsafe.Sizeof(info))
		if ok, _, _ := listNext.Call(list, i, uintptr(unsafe.Pointer(&info))); ok == 0 {
			return
		}
		class := about(list, &info, aboutClass)
		if !classes[class] {
			continue
		}
		name := cmp.Or(about(list, &info, aboutName), about(list, &info, aboutDescription))
		version := version(about(list, &info, aboutDriver))
		if name == "" || version == "" || strings.HasPrefix(strings.ToLower(name), "microsoft ") {
			continue
		}
		if !do(list, &info, Device{name, class, version}) {
			return
		}
	}
}

func about(list uintptr, info *deviceInfo, what uintptr) string {
	var text [512]uint16
	if ok, _, _ := listAbout.Call(list, uintptr(unsafe.Pointer(info)), what, 0, uintptr(unsafe.Pointer(&text[0])), unsafe.Sizeof(text)-2, 0); ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(text[:])
}

func version(driver string) string {
	if driver == "" {
		return ""
	}
	key, err := winreg.Open(winreg.Machine, classKey+driver, winreg.View64)
	if err != nil {
		return ""
	}
	defer key.Close()
	return key.Text("DriverVersion")
}

func Present() []Device {
	var devices []Device
	each(func(_ uintptr, _ *deviceInfo, device Device) bool {
		devices = append(devices, device)
		return true
	})
	return devices
}

func Rollback(name string) Result {
	result, err := Result{Device: name}, errMissing
	each(func(list uintptr, info *deviceInfo, device Device) bool {
		if device.Name != name {
			return true
		}
		result.Before = device.Version
		var restart uint32
		ok, _, failure := goBack.Call(list, uintptr(unsafe.Pointer(info)), 0, withoutWindow, uintptr(unsafe.Pointer(&restart)))
		switch {
		case ok != 0:
			err, result.Restart = nil, restart != 0
		case errors.Is(failure, syscall.Errno(noMoreItems)):
			err = ErrNoPrevious
		default:
			err = fmt.Errorf("Windows didn't go back to the previous driver: %w", failure)
		}
		return false
	})
	if err != nil {
		result.Failure = err.Error()
		return result
	}
	for _, device := range Present() {
		if device.Name == name {
			result.After = device.Version
		}
	}
	return result
}
