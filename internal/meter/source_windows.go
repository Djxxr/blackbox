package meter

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/graphics"
	"blackbox/internal/record"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	iphlpapi = syscall.NewLazyDLL("iphlpapi.dll")

	getSystemTimes      = kernel32.NewProc("GetSystemTimes")
	globalMemoryStatus  = kernel32.NewProc("GlobalMemoryStatusEx")
	getLogicalDrives    = kernel32.NewProc("GetLogicalDrives")
	getDriveType        = kernel32.NewProc("GetDriveTypeW")
	getSystemDirectory  = kernel32.NewProc("GetSystemDirectoryW")
	getDiskFreeSpace    = kernel32.NewProc("GetDiskFreeSpaceExW")
	querySystem         = ntdll.NewProc("NtQuerySystemInformation")
	getForegroundWindow = user32.NewProc("GetForegroundWindow")
	getWindowProcess    = user32.NewProc("GetWindowThreadProcessId")
	getIfTable          = iphlpapi.NewProc("GetIfTable2")
	freeMibTable        = iphlpapi.NewProc("FreeMibTable")
)

const (
	processInformation = 5
	lengthMismatch     = 0xc0000004
	diskPerformance    = 0x70020 // IOCTL_DISK_PERFORMANCE
	maxDisks           = 16
	operationalUp      = 1
	hardwareInterface  = 1
	fixedDrive         = 3
	diskSearchEvery    = 5 * time.Minute
)

// Volumes returns built-in disks, from the system one. USB sticks and network drives are skipped.
func Volumes() []Volume {
	var volumes []Volume
	system := filepath.VolumeName(system32()) + `\`
	present, _, _ := getLogicalDrives.Call()
	for i := range 26 {
		root := string(rune('A'+i)) + `:\`
		path, _ := syscall.UTF16PtrFromString(root)
		if present&(1<<i) == 0 {
			continue
		}
		if kind, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(path))); kind != fixedDrive {
			continue
		}
		volume := Volume{Name: root[:2]}
		getDiskFreeSpace.Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&volume.Free)), uintptr(unsafe.Pointer(&volume.Total)), 0)
		if volume.Total == 0 {
			continue
		}
		if strings.EqualFold(root, system) {
			volumes = append([]Volume{volume}, volumes...)
		} else {
			volumes = append(volumes, volume)
		}
	}
	return volumes
}

type source struct {
	buffer   []byte
	disks    map[string]syscall.Handle
	searched time.Time
	card     *graphics.Reader // nil when only programs are needed
}

// programsOnly is a source for the list of programs: without disks, network and the graphics card.
func programsOnly() *source { return &source{buffer: make([]byte, 1<<19)} }

func newSource() *source { return &source{card: graphics.NewReader(), buffer: make([]byte, 1<<19)} }

func (s *source) read() (reading, error) {
	result := reading{gpu: record.NoGPU, diskBusy: map[string]uint64{}}
	var idle, kernel, user syscall.Filetime
	if ok, _, err := getSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); ok == 0 {
		return result, fmt.Errorf("processor time: %w", err)
	}
	result.total = ticks(kernel) + ticks(user) // kernel time includes idling
	result.busy = result.total - ticks(idle)

	if s.card == nil {
		return result, s.readProcesses(&result)
	}
	memory := memoryStatus{length: uint32(unsafe.Sizeof(memoryStatus{}))}
	globalMemoryStatus.Call(uintptr(unsafe.Pointer(&memory)))
	result.memTotal, result.memUsed = memory.totalPhysical, memory.totalPhysical-memory.freePhysical

	s.readDisks(&result)
	s.readNetwork(&result)
	s.readCard(&result)
	if err := s.readProcesses(&result); err != nil {
		return result, err
	}
	var pid uint32
	if window, _, _ := getForegroundWindow.Call(); window != 0 {
		getWindowProcess.Call(window, uintptr(unsafe.Pointer(&pid)))
		for id, process := range result.processes {
			if id.pid == pid && pid != 0 {
				result.front = process.name
			}
		}
	}
	return result, nil
}

type memoryStatus struct {
	length, load                                     uint32
	totalPhysical, freePhysical, totalPage, freePage uint64
	totalVirtual, freeVirtual, freeExtendedVirtual   uint64
}

// processEntry is SYSTEM_PROCESS_INFORMATION. One call gives the counters of all processes,
// other people's too, without opening each one. That is why measuring costs almost nothing.
type processEntry struct {
	next, threads                            uint32
	privateWorkingSet                        int64
	hardFaults, threadsPeak                  uint32
	cycles                                   uint64
	created, user, kernel                    int64
	nameLength, nameCapacity                 uint16
	name                                     *uint16
	priority                                 int32
	pid, parent                              uintptr
	handles, session                         uint32
	key, peakVirtual, virtual                uintptr
	pageFaults                               uint32
	peakWorkingSet, workingSet               uintptr
	peakPaged, paged, peakNonPaged, nonPaged uintptr
	pagefile, peakPagefile, private          uintptr
	reads, writes, others                    int64
	readBytes, writeBytes, otherBytes        int64
}

func (s *source) readProcesses(result *reading) error {
	for {
		var needed uint32
		status, _, _ := querySystem.Call(processInformation, uintptr(unsafe.Pointer(&s.buffer[0])), uintptr(len(s.buffer)), uintptr(unsafe.Pointer(&needed)))
		if uint32(status) == lengthMismatch {
			s.buffer = make([]byte, int(needed)+1<<16)
			continue
		}
		if status != 0 {
			return fmt.Errorf("list of processes: code %#x", uint32(status))
		}
		break
	}
	result.processes = make(map[processID]process, 300)
	for offset := uintptr(0); ; {
		entry := (*processEntry)(unsafe.Pointer(&s.buffer[offset]))
		if entry.pid != 0 { // zero is idling
			name := "System"
			if entry.name != nil {
				name = syscall.UTF16ToString(unsafe.Slice(entry.name, entry.nameLength/2))
			}
			result.processes[processID{uint32(entry.pid), uint64(entry.created)}] = process{
				name: name,
				cpu:  uint64(entry.user + entry.kernel),
				mem:  uint64(entry.privateWorkingSet),
				io:   uint64(entry.readBytes + entry.writeBytes),
			}
		}
		if entry.next == 0 {
			return nil
		}
		offset += uintptr(entry.next)
	}
}

type diskCounters struct {
	bytesRead, bytesWritten, readTime, writeTime, idleTime int64
	reads, writes, queue, splits                           uint32
	queryTime                                              int64
	device                                                 uint32
	manager                                                [8]uint16
}

func (s *source) readDisks(result *reading) {
	if time.Since(s.searched) > diskSearchEvery {
		s.searched = time.Now()
		for _, handle := range s.disks {
			syscall.CloseHandle(handle)
		}
		s.disks = map[string]syscall.Handle{}
		for i := range maxDisks {
			name := fmt.Sprintf(`\\.\PhysicalDrive%d`, i)
			path, _ := syscall.UTF16PtrFromString(name)
			// Zero rights: asking for counters is allowed, reading the disk isn't. No administrator needed.
			handle, err := syscall.CreateFile(path, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
			if err == nil {
				s.disks[name] = handle
			}
		}
	}
	for name, handle := range s.disks {
		var counters diskCounters
		var size uint32
		err := syscall.DeviceIoControl(handle, diskPerformance, nil, 0,
			(*byte)(unsafe.Pointer(&counters)), uint32(unsafe.Sizeof(counters)), &size, nil)
		if err == nil {
			result.diskBusy[name] = uint64(max(0, counters.queryTime-counters.idleTime)) / 10_000
		}
	}
}

// interfaceRow to MIB_IF_ROW2.
type interfaceRow struct {
	luid                                                             uint64
	index                                                            uint32
	guid                                                             [16]byte
	alias, description                                               [257]uint16
	addressLength                                                    uint32
	address, permanentAddress                                        [32]byte
	mtu, kind, tunnel, media, medium, access, direction              uint32
	flags                                                            uint8
	operational, administrative, connected                           uint32
	network                                                          [16]byte
	connection                                                       uint32
	sendSpeed, receiveSpeed                                          uint64
	in, inUnicast, inOther, inDiscards, inErrors, inUnknown          uint64
	inUnicastBytes, inMulticastBytes, inBroadcastBytes               uint64
	out, outUnicast, outOther, outDiscards, outErrors                uint64
	outUnicastBytes, outMulticastBytes, outBroadcastBytes, outQueued uint64
}

func (s *source) readNetwork(result *reading) {
	var table *struct {
		count uint32
		rows  [1]interfaceRow
	}
	if code, _, _ := getIfTable.Call(uintptr(unsafe.Pointer(&table))); code != 0 || table == nil {
		return
	}
	defer freeMibTable.Call(uintptr(unsafe.Pointer(table)))
	for _, row := range unsafe.Slice(&table.rows[0], table.count) {
		if row.flags&hardwareInterface != 0 && row.operational == operationalUp {
			result.netIn += row.in
			result.netOut += row.out
		}
	}
}

func (s *source) readCard(result *reading) {
	if state, ok := s.card.Read(false); ok {
		result.gpu = uint16(math.Round(state.Load * 10))
		result.gpuTemp = uint8(min(state.Temperature, 255))
	}
}

func system32() string {
	var path [syscall.MAX_PATH]uint16
	getSystemDirectory.Call(uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	return syscall.UTF16ToString(path[:])
}

func ticks(t syscall.Filetime) uint64 { return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime) }
