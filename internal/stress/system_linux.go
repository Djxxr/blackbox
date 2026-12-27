package stress

import (
	"os"
	"strings"
	"syscall"
	"unsafe"

	"fmt"
	"time"
)

// politely gives way to other programs, so that the window keeps working and the test can be stopped.
func politely() { syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10) }

func pin(core int) {
	var mask [16]uint64
	if core < len(mask)*64 {
		mask[core/64] = 1 << (core % 64)
		syscall.RawSyscall(syscall.SYS_SCHED_SETAFFINITY, 0, unsafe.Sizeof(mask), uintptr(unsafe.Pointer(&mask)))
	}
}

// Memory gives total and available RAM in MB.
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

// Booted returns the moment the computer last started.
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
