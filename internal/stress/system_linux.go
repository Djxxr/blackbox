package stress

import (
	"os"
	"strings"
	"syscall"
	"unsafe"

	"fmt"
	"time"
)

// politely ustępuje reszcie programów, żeby okno dalej działało i dało się przerwać test.
func politely() { syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10) }

func pin(core int) {
	var mask [16]uint64
	if core < len(mask)*64 {
		mask[core/64] = 1 << (core % 64)
		syscall.RawSyscall(syscall.SYS_SCHED_SETAFFINITY, 0, unsafe.Sizeof(mask), uintptr(unsafe.Pointer(&mask)))
	}
}

// Memory podaje cały i dostępny RAM w MB.
func Memory() (total, free int) {
	content, _ := os.ReadFile("/proc/meminfo")
	for line := range strings.Lines(string(content)) {
		var name string
		var kilobytes int
		fmt.Sscan(line, &name, &kilobytes)
		switch name {
		case "MemTotal:":
			total = kilobytes >> 10
		case "MemAvailable:":
			free = kilobytes >> 10
		}
	}
	return total, free
}

// Booted zwraca chwilę ostatniego startu komputera.
func Booted() time.Time {
	content, _ := os.ReadFile("/proc/stat")
	for line := range strings.Lines(string(content)) {
		var name string
		var seconds int64
		if fmt.Sscan(line, &name, &seconds); name == "btime" {
			return time.Unix(seconds, 0)
		}
	}
	return time.Time{}
}
