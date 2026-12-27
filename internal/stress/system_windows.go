package stress

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	setPriority    = kernel32.NewProc("SetPriorityClass")
	setAffinity    = kernel32.NewProc("SetThreadAffinityMask")
	currentThread  = kernel32.NewProc("GetCurrentThread")
	executionState = kernel32.NewProc("SetThreadExecutionState")
	memoryStatus   = kernel32.NewProc("GlobalMemoryStatusEx")
	tickCount      = kernel32.NewProc("GetTickCount64")
)

// politely ustępuje reszcie programów, żeby okno dalej działało i dało się przerwać test. Nie pozwala też komputerowi zasnąć.
func politely() {
	const belowNormal, keep, system = 0x4000, 0x80000000, 1
	self, _ := syscall.GetCurrentProcess()
	setPriority.Call(uintptr(self), belowNormal)
	runtime.LockOSThread() // ta prośba żyje razem z wątkiem
	executionState.Call(keep | system)
}

func pin(core int) {
	if core < 64 {
		thread, _, _ := currentThread.Call()
		setAffinity.Call(thread, 1<<core)
	}
}

// Memory podaje cały i dostępny RAM w MB.
func Memory() (total, free int) {
	var status struct {
		length, load                                                          uint32
		total, free, totalPage, freePage, totalVirtual, freeVirtual, extended uint64
	}
	status.length = uint32(unsafe.Sizeof(status))
	memoryStatus.Call(uintptr(unsafe.Pointer(&status)))
	return int(status.total >> 20), int(status.free >> 20)
}

// Booted zwraca chwilę ostatniego startu komputera.
func Booted() time.Time {
	milliseconds, _, _ := tickCount.Call()
	return time.Now().Add(-time.Duration(milliseconds) * time.Millisecond)
}
