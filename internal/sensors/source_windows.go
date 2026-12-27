package sensors

import (
	"strings"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/graphics"
	"blackbox/internal/pdh"
	"blackbox/internal/winreg"
)

// HasBoard says whether the system itself gives the sensors of the board and processor.
const HasBoard = false

var (
	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	setupapi        = syscall.NewLazyDLL("setupapi.dll")
	openFileMapping = kernel32.NewProc("OpenFileMappingW")
	virtualQuery    = kernel32.NewProc("VirtualQuery")
	classDevices    = setupapi.NewProc("SetupDiGetClassDevsW")
	eachInterface   = setupapi.NewProc("SetupDiEnumDeviceInterfaces")
	interfaceDetail = setupapi.NewProc("SetupDiGetDeviceInterfaceDetailW")
	destroyList     = setupapi.NewProc("SetupDiDestroyDeviceInfoList")

	batteryClass = syscall.GUID{Data1: 0x72631e54, Data2: 0x78a4, Data3: 0x11d0, Data4: [8]byte{0xbc, 0xf7, 0x00, 0xaa, 0x00, 0xb7, 0xb3, 0x2a}}
)

const (
	mapRead            = 4
	presentInterfaces  = 0x12
	batteryTag         = 0x294040
	batteryInformation = 0x294044
	batteryStatus      = 0x29404c
	unknownCapacity    = 0xffffffff
	unknownRate        = -0x80000000
	mostBatteries      = 4
	listAgain          = 10 * time.Minute
	processorKey       = `HARDWARE\DESCRIPTION\System\CentralProcessor\0`
)

type native struct {
	card      *graphics.Reader
	clock     *pdh.Counter
	base      float64 // MHz
	processor string
	batteries []string
	listed    time.Time
}

func newNative() *native {
	n := &native{card: graphics.NewReader(), clock: pdh.New(`\Processor Information(_Total)\% Processor Performance`)}
	if key, err := winreg.Open(syscall.HKEY_LOCAL_MACHINE, processorKey, 0); err == nil {
		defer key.Close()
		megahertz, _ := key.Number("~MHz")
		n.base, n.processor = float64(megahertz), strings.TrimSpace(key.Text("ProcessorNameString"))
	}
	return n
}

func (n *native) read() []Reading {
	var readings []Reading
	if values, ok := n.clock.Read(); ok && n.base > 0 {
		for _, percent := range values {
			readings = append(readings, Reading{Clock, CPU, n.processor, "Average clock", percent / 100 * n.base})
			break
		}
	}
	readings = append(readings, readCard(n.card)...)
	if graphics.Battery() {
		if time.Since(n.listed) > listAgain {
			n.batteries, n.listed = listBatteries(), time.Now()
		}
		for i, path := range n.batteries {
			readings = append(readings, readBattery(path, i)...)
		}
	}
	return readings
}

// hwinfo reads HWiNFO's shared memory if the user turned on Shared Memory Support in it.
func hwinfo() []Reading {
	return parseHwinfo(readMapping(`Global\HWiNFO_SENS_SM2`, hwinfoMost), time.Now())
}

// readMapping copies at most `most` bytes of another program's shared memory.
func readMapping(title string, most uintptr) []byte {
	name, _ := syscall.UTF16PtrFromString(title)
	handle, _, _ := openFileMapping.Call(mapRead, 0, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		return nil
	}
	defer syscall.CloseHandle(syscall.Handle(handle))
	address, err := syscall.MapViewOfFile(syscall.Handle(handle), mapRead, 0, 0, 0)
	if err != nil {
		return nil
	}
	defer syscall.UnmapViewOfFile(address)
	var region struct {
		base, allocation uintptr
		protection       uint32
		partition        uint16
		size             uintptr
		state, now, kind uint32
	}
	if size, _, _ := virtualQuery.Call(address, uintptr(unsafe.Pointer(&region)), unsafe.Sizeof(region)); size == 0 {
		return nil
	}
	view := *(*unsafe.Pointer)(unsafe.Pointer(&address))
	data := make([]byte, min(region.size, most))
	copy(data, unsafe.Slice((*byte)(view), len(data)))
	return data
}

type deviceInterface struct {
	size     uint32
	class    syscall.GUID
	flags    uint32
	reserved uintptr
}

func listBatteries() []string {
	list, _, _ := classDevices.Call(uintptr(unsafe.Pointer(&batteryClass)), 0, 0, presentInterfaces)
	if list == uintptr(syscall.InvalidHandle) {
		return nil
	}
	defer destroyList.Call(list)
	var paths []string
	for i := range mostBatteries {
		device := deviceInterface{size: uint32(unsafe.Sizeof(deviceInterface{}))}
		if ok, _, _ := eachInterface.Call(list, 0, uintptr(unsafe.Pointer(&batteryClass)), uintptr(i), uintptr(unsafe.Pointer(&device))); ok == 0 {
			break
		}
		detail := struct {
			size uint32
			path [512]uint16
		}{size: 8} // this is the size of the structure on 64-bit Windows
		if ok, _, _ := interfaceDetail.Call(list, uintptr(unsafe.Pointer(&device)), uintptr(unsafe.Pointer(&detail)), unsafe.Sizeof(detail), 0, 0); ok != 0 {
			paths = append(paths, syscall.UTF16ToString(detail.path[:]))
		}
	}
	return paths
}

func readBattery(path string, index int) []Reading {
	name, _ := syscall.UTF16PtrFromString(path)
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(handle)
	ask := func(code uint32, question unsafe.Pointer, size uintptr, answer unsafe.Pointer, room uintptr) bool {
		var got uint32
		return syscall.DeviceIoControl(handle, code, (*byte)(question), uint32(size), (*byte)(answer), uint32(room), &got, nil) == nil
	}
	var wait, tag uint32
	if !ask(batteryTag, unsafe.Pointer(&wait), 4, unsafe.Pointer(&tag), 4) || tag == 0 {
		return nil
	}
	question := struct {
		tag, level uint32
		rate       int32
	}{tag: tag}
	var facts struct {
		capabilities                                   uint32
		technology                                     uint8
		_                                              [3]uint8
		chemistry                                      [4]uint8
		design, full, alert, warning, critical, cycles uint32
	}
	ask(batteryInformation, unsafe.Pointer(&question), unsafe.Sizeof(question), unsafe.Pointer(&facts), unsafe.Sizeof(facts))
	moment := struct{ tag, timeout, state, low, high uint32 }{tag: tag}
	var status struct {
		state, capacity, voltage uint32
		rate                     int32
	}
	if !ask(batteryStatus, unsafe.Pointer(&moment), unsafe.Sizeof(moment), unsafe.Pointer(&status), unsafe.Sizeof(status)) {
		return nil
	}
	device := "Battery"
	if index > 0 {
		device += " 2"
	}
	var readings []Reading
	if facts.full > 0 && facts.full != unknownCapacity && status.capacity != unknownCapacity {
		readings = append(readings, Reading{Level, Battery, device, Charge, min(100*float64(status.capacity)/float64(facts.full), 100)})
	}
	if facts.design > 0 && facts.design != unknownCapacity && facts.full > 0 && facts.full != unknownCapacity {
		readings = append(readings, Reading{Level, Battery, device, Health, min(100*float64(facts.full)/float64(facts.design), 100)})
	}
	if status.voltage != unknownCapacity {
		readings = append(readings, Reading{Voltage, Battery, device, "Voltage", float64(status.voltage) / 1000})
	}
	if status.rate != unknownRate {
		readings = append(readings, Reading{Power, Battery, device, "Power draw", max(float64(status.rate), -float64(status.rate)) / 1000})
	}
	return readings
}
