package optimize

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

func systemRoot() string { return "/" }

// occupied counts blocks, not length, because a file may have holes.
func occupied(info fs.FileInfo) int64 {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return stat.Blocks * 512
	}
	return info.Size()
}

func deviceOf(path string) uint64 {
	info, err := os.Lstat(path)
	if err != nil {
		return 0
	}
	return info.Sys().(*syscall.Stat_t).Dev
}

// elsewhere skips other disks and file systems, e.g. /proc.
func elsewhere(info fs.FileInfo, device uint64) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Dev != device
}

func places() []place {
	cache, _ := os.UserCacheDir()
	return []place{
		{id: "thumbnails", title: "Thumbnail cache", note: "The system will make them again when they are needed.", path: filepath.Join(cache, "thumbnails")},
	}
}

func trashPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local/share/Trash")
}

func trash() (size, count int64, known bool) {
	if _, err := os.Stat(trashPath()); err != nil {
		return 0, 0, false
	}
	size, count = measure(place{path: trashPath()})
	return size, count, true
}

func clearTrash() error {
	var failures []error
	for _, name := range []string{"files", "info"} {
		directory := filepath.Join(trashPath(), name)
		entries, _ := os.ReadDir(directory)
		for _, entry := range entries {
			failures = append(failures, os.RemoveAll(filepath.Join(directory, entry.Name())))
		}
	}
	return errors.Join(failures...)
}

const caseless = false

// Volumes gives the system and the disks mounted by the desktop.
func Volumes() []string {
	volumes := []string{"/"}
	home, _ := os.UserHomeDir()
	if deviceOf(home) != deviceOf("/") {
		volumes = append(volumes, "/home")
	}
	name := filepath.Base(home)
	for _, place := range []string{"/run/media/" + name, "/media/" + name, "/mnt"} {
		entries, _ := os.ReadDir(place)
		for _, entry := range entries {
			if path := filepath.Join(place, entry.Name()); entry.IsDir() && deviceOf(path) != deviceOf(place) {
				volumes = append(volumes, path)
			}
		}
	}
	return volumes
}

func keptPlaces() []string {
	home, _ := os.UserHomeDir()
	places := []string{"/", "/home", "/root", "/opt", "/mnt", "/media", home}
	for _, name := range []string{"usr", "etc", "boot", "efi", "var", "bin", "sbin", "lib", "lib64", "proc", "sys", "dev", "run", "nix", "snap"} {
		places = append(places, "/"+name+wholeMark)
	}
	for _, name := range []string{".config", ".local", ".local/share", ".cache", "Documents", "Documents", "Desktop", "Desktop", "Downloads", "Downloads", "Pictures", "Pictures", "Videos", "Videos", "Music", "Music"} {
		places = append(places, filepath.Join(home, name))
	}
	return places
}

func knownPlaces() *labels {
	home, _ := os.UserHomeDir()
	cache, _ := os.UserCacheDir()
	return linuxLabels(home, cache)
}
