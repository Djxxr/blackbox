package tune

import (
	"syscall"
	"unsafe"
)

var (
	configManager = syscall.NewLazyDLL("cfgmgr32.dll")
	deviceListLen = configManager.NewProc("CM_Get_Device_ID_List_SizeW")
	deviceList    = configManager.NewProc("CM_Get_Device_ID_ListW")
	locateDevice  = configManager.NewProc("CM_Locate_DevNodeW")
	deviceStatus  = configManager.NewProc("CM_Get_DevNode_Status")
	deviceText    = configManager.NewProc("CM_Get_DevNode_Registry_PropertyW")
)

// brokenDevices asks Windows about the same thing that Device Manager marks with an exclamation mark. Only connected devices.
func brokenDevices() []Device {
	const presentOnly, hasProblem = 0x100, 0x400
	const noDriver, disabled, gone, restart = 28, 22, 45, 14
	var size uint32
	if code, _, _ := deviceListLen.Call(uintptr(unsafe.Pointer(&size)), 0, presentOnly); code != 0 || size == 0 {
		return nil
	}
	buffer := make([]uint16, size)
	if code, _, _ := deviceList.Call(0, uintptr(unsafe.Pointer(&buffer[0])), uintptr(size), presentOnly); code != 0 {
		return nil
	}
	var found []Device
	for start, i := 0, 0; i < len(buffer); i++ {
		if buffer[i] != 0 {
			continue
		}
		if i == start {
			break
		}
		id := &buffer[start]
		start = i + 1
		var node, status, problem uint32
		if code, _, _ := locateDevice.Call(uintptr(unsafe.Pointer(&node)), uintptr(unsafe.Pointer(id)), 0); code != 0 {
			continue
		}
		if code, _, _ := deviceStatus.Call(uintptr(unsafe.Pointer(&status)), uintptr(unsafe.Pointer(&problem)), uintptr(node), 0); code != 0 || status&hasProblem == 0 {
			continue
		}
		if problem == disabled || problem == gone || problem == restart {
			continue
		}
		found = append(found, Device{Name: deviceName(node), NoDriver: problem == noDriver, Code: int(problem)})
	}
	return found
}

func deviceName(node uint32) string {
	const friendly, description = 0x0d, 0x01
	for _, property := range []uintptr{friendly, description} {
		var text [256]uint16
		size := uint32(unsafe.Sizeof(text))
		if code, _, _ := deviceText.Call(uintptr(node), property, 0, uintptr(unsafe.Pointer(&text)), uintptr(unsafe.Pointer(&size)), 0); code == 0 {
			if name := syscall.UTF16ToString(text[:]); name != "" {
				return name
			}
		}
	}
	return "unknown device"
}
