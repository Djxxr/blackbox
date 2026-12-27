package trace

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/disks"
	"blackbox/internal/etw"
)

// NeedsAdmin: Windows gives kernel events only to the administrator.
const NeedsAdmin = true

const (
	sessionName = "Blackbox Freeze"

	flagInterrupt = 0x40
	flagDPC       = 0x20
	flagDisk      = 0x100

	opThreadedDPC = 66
	opISR         = 67
	opDPC         = 68
	opTimerDPC    = 69
	opDiskRead    = 10
	opDiskWrite   = 11
	opDiskFlush   = 14

	beat         = 5 * time.Millisecond
	longestEvent = time.Minute // a longer one is a reading error, not an event
)

var (
	advapi32    = syscall.NewLazyDLL("advapi32.dll")
	psapi       = syscall.NewLazyDLL("psapi.dll")
	kernel32    = syscall.NewLazyDLL("kernel32.dll")
	winmm       = syscall.NewLazyDLL("winmm.dll")
	enumDrivers = psapi.NewProc("EnumDeviceDrivers")
	driverName  = psapi.NewProc("GetDeviceDriverBaseNameW")
	lookup      = advapi32.NewProc("LookupPrivilegeValueW")
	adjust      = advapi32.NewProc("AdjustTokenPrivileges")
	fineTimer   = winmm.NewProc("timeBeginPeriod")
	coarseTimer = winmm.NewProc("timeEndPeriod")

	perfInfo = syscall.GUID{Data1: 0xce1dbfb4, Data2: 0x137e, Data3: 0x4da6, Data4: [8]byte{0x87, 0xb0, 0x3f, 0x59, 0xaa, 0x10, 0x2c, 0xbc}}
	diskIO   = syscall.GUID{Data1: 0x3d6fa8d4, Data2: 0xfe05, Data3: 0x11d0, Data4: [8]byte{0x9d, 0xda, 0x00, 0xc0, 0x4f, 0xd7, 0xba, 0x7c}}
	ownGUID  = syscall.GUID{Data1: 0x6b1bb0c1, Data2: 0x2f5d, Data3: 0x4d6e, Data4: [8]byte{0x9a, 0x41, 0x42, 0x6c, 0x61, 0x63, 0x6b, 0x62}}
)

type area struct {
	base uint64
	name string
}

// drivers says at which address each driver begins. Newer versions of Windows show addresses only with the debug privilege.
func drivers() []area {
	allowDebug()
	bases := make([]uintptr, 2048)
	var needed uint32
	if ok, _, _ := enumDrivers.Call(uintptr(unsafe.Pointer(&bases[0])), uintptr(len(bases))*unsafe.Sizeof(bases[0]), uintptr(unsafe.Pointer(&needed))); ok == 0 {
		return nil
	}
	areas := []area{}
	for _, base := range bases[:min(len(bases), int(needed/uint32(unsafe.Sizeof(bases[0]))))] {
		var name [260]uint16
		if length, _, _ := driverName.Call(base, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name))); base != 0 && length > 0 {
			areas = append(areas, area{uint64(base), syscall.UTF16ToString(name[:])})
		}
	}
	slices.SortFunc(areas, func(a, b area) int { return compare(a.base, b.base) })
	return areas
}

func compare(a, b uint64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

const largestDriver = 512 << 20

func owner(areas []area, address uint64) string {
	at, exact := slices.BinarySearchFunc(areas, address, func(one area, address uint64) int { return compare(one.base, address) })
	if !exact {
		at--
	}
	if at < 0 || address-areas[at].base > largestDriver {
		return "unknown driver"
	}
	return areas[at].name
}

func allowDebug() {
	var token syscall.Token
	process, _ := syscall.GetCurrentProcess()
	const adjustPrivileges = 0x20
	if syscall.OpenProcessToken(process, adjustPrivileges|syscall.TOKEN_QUERY, &token) != nil {
		return
	}
	defer token.Close()
	privileges := struct {
		count uint32
		id    [2]uint32
		on    uint32
	}{count: 1, on: 2}
	name, _ := syscall.UTF16PtrFromString("SeDebugPrivilege")
	if ok, _, _ := lookup.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&privileges.id))); ok != 0 {
		adjust.Call(uintptr(token), 0, uintptr(unsafe.Pointer(&privileges)), 0, 0, 0)
	}
}

// decoder turns kernel events into actions. Separate, because it can be checked without Windows.
type decoder struct {
	collector interface {
		driver(name string, end time.Time, length time.Duration)
		disk(name, program string, end time.Time, length time.Duration)
	}
	least   time.Duration // shorter driver routines aren't even looked up, because there are thousands of them every second
	areas   []area
	clock   etw.Clock
	disks   map[uint32]string
	threads func(uint32) string
}

func (d *decoder) add(provider syscall.GUID, op uint8, stamp int64, data []byte) {
	length := d.clock.Length
	switch {
	case provider == perfInfo && op >= opThreadedDPC && op <= opTimerDPC && len(data) >= 16:
		began := int64(binary.LittleEndian.Uint64(data))
		if took := length(stamp - began); took >= d.least && took >= 0 && took < longestEvent {
			d.collector.driver(owner(d.areas, binary.LittleEndian.Uint64(data[8:])), d.clock.Moment(stamp), took)
		}
	case provider == diskIO && (op == opDiskRead || op == opDiskWrite) && len(data) >= 48:
		took := length(int64(binary.LittleEndian.Uint64(data[40:])))
		if took < 0 || took > longestEvent {
			return
		}
		program := ""
		if len(data) >= 52 && milliseconds(took) >= lateDisk {
			program = d.threads(binary.LittleEndian.Uint32(data[48:]))
		}
		number := binary.LittleEndian.Uint32(data)
		name := d.disks[number]
		if name == "" {
			name = fmt.Sprintf("disk %d", number)
		}
		d.collector.disk(name, program, d.clock.Moment(stamp), took)
	}
}

// Run records for the given time or until `stop` is closed.
func Run(length time.Duration, stop <-chan struct{}, progress func(percent int)) (Report, error) {
	clock := etw.NewClock()
	c := newCollector(clock.Start)
	decoder := &decoder{collector: c, areas: drivers(), clock: clock, disks: disks.Names(), threads: threadOwner}
	session, err := etw.Start(sessionName, ownGUID, flagDPC|flagInterrupt|flagDisk, nil, func(event etw.Event) {
		decoder.add(event.Provider, event.Op, event.Ticks, event.Data)
	})
	if err != nil {
		return Report{}, err
	}
	stalls := watchStalls(length, stop, progress)
	lost, err := session.Stop()
	if err != nil { // the event thread is still writing, so the gathered data can't be read
		return Report{}, err
	}
	for _, stall := range stalls {
		c.stall(stall[0], stall[1])
	}
	report := c.report(time.Now())
	report.Lost = lost
	if len(report.Drivers) == 0 && len(report.Disks) == 0 {
		report.Problem = "Windows delivered no events, so only the hitches themselves are visible."
	}
	return report, nil
}

// watchStalls wakes up every few milliseconds with high priority. When even that is late, the whole computer stands still.
func watchStalls(length time.Duration, stop <-chan struct{}, progress func(int)) [][2]time.Time {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fineTimer.Call(1)
	defer coarseTimer.Call(1)
	setPriority := kernel32.NewProc("SetThreadPriority")
	thread, _, _ := kernel32.NewProc("GetCurrentThread").Call()
	setPriority.Call(thread, 15)
	defer setPriority.Call(thread, 0)
	stalls := [][2]time.Time{}
	began, last, told := time.Now(), time.Now(), -1
	for {
		select {
		case <-stop:
			return stalls
		default:
		}
		time.Sleep(beat)
		now := time.Now()
		if milliseconds(now.Sub(last)-beat) >= stallFrom {
			stalls = append(stalls, [2]time.Time{last, now})
		}
		last = now
		if percent := int(100 * now.Sub(began) / length); percent != told {
			told = percent
			go progress(min(percent, 100))
		}
		if now.Sub(began) >= length {
			return stalls
		}
	}
}

// threadOwner says which program a thread belongs to.
func threadOwner(thread uint32) string {
	const queryLimited = 0x800
	handle, _, _ := kernel32.NewProc("OpenThread").Call(queryLimited, 0, uintptr(thread))
	if handle == 0 {
		return ""
	}
	defer syscall.CloseHandle(syscall.Handle(handle))
	process, _, _ := kernel32.NewProc("GetProcessIdOfThread").Call(handle)
	opened, _, _ := kernel32.NewProc("OpenProcess").Call(0x1000, 0, process) // only the name, without access to the memory
	if opened == 0 {
		return ""
	}
	defer syscall.CloseHandle(syscall.Handle(opened))
	var path [1024]uint16
	size := uint32(len(path))
	if ok, _, _ := kernel32.NewProc("QueryFullProcessImageNameW").Call(opened, 0, uintptr(unsafe.Pointer(&path[0])), uintptr(unsafe.Pointer(&size))); ok == 0 {
		return ""
	}
	full := syscall.UTF16ToString(path[:size])
	return full[strings.LastIndexByte(full, '\\')+1:]
}
