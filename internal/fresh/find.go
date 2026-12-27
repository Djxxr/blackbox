package fresh

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Target is a place for the profile file.
type Target struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Survives bool   `json:"survives"` // whether the file survives formatting the system disk
}

const folderName = "Blackbox"

func FileName() string {
	host, _ := os.Hostname()
	host = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return -1
	}, host)
	if host == "" {
		host = "computer"
	}
	return host + "-" + time.Now().Format("2006-01-02") + Extension
}

// Targets says where a profile can be saved. Other disks come first, because the system disk disappears with the format.
func Targets() []Target {
	targets := []Target{}
	for _, drive := range otherDrives() {
		targets = append(targets, Target{filepath.Join(drive, folderName), drive, true})
	}
	return append(targets, Target{filepath.Join(documents(), folderName), "Documents", false})
}

type Found struct {
	Path string    `json:"path"`
	Made time.Time `json:"made"`
	Size int64     `json:"size"`
}

// Find looks for profiles where Blackbox saves them and where downloaded files usually land.
func Find() []Found {
	home, _ := os.UserHomeDir()
	places := []string{filepath.Join(home, "Downloads"), filepath.Join(home, "Desktop"), documents()}
	for _, target := range Targets() {
		places = append(places, target.Path, filepath.Dir(target.Path))
	}
	found := []Found{}
	for _, place := range places {
		entries, err := os.ReadDir(place)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			path := filepath.Join(place, entry.Name())
			info, err := entry.Info()
			if err == nil && info.Mode().IsRegular() && filepath.Ext(path) == Extension && !slices.ContainsFunc(found, func(one Found) bool { return one.Path == path }) {
				found = append(found, Found{path, info.ModTime(), info.Size()})
			}
		}
	}
	slices.SortFunc(found, func(a, b Found) int { return b.Made.Compare(a.Made) })
	return found
}
