package disks

import (
	"os"
	"syscall"
)

func openDirect(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_DIRECT|syscall.O_DSYNC, 0o600)
}

func freeSpace(directory string) (int64, error) {
	var stat syscall.Statfs_t
	err := syscall.Statfs(directory, &stat)
	return int64(stat.Bavail) * stat.Bsize, err
}
