package self

import (
	"os"
	"strconv"
	"syscall"
)

// LetGo stops children from inheriting the pipe that keeps the AppImage mounted.
func LetGo() {
	if os.Getenv("APPIMAGE") == "" {
		return
	}
	entries, _ := os.ReadDir("/proc/self/fd")
	for _, entry := range entries {
		if fd, err := strconv.Atoi(entry.Name()); err == nil && fd > 2 {
			syscall.CloseOnExec(fd)
		}
	}
}
