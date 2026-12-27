package optimize

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	week    = 7 * 24 * time.Hour
	trashID = "trash"
)

// place is the only places where Blackbox deletes anything.
type place struct {
	id, title, note, path string
	older                 time.Duration // newer files stay, because someone may be using them
}

type Cleanup struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Note  string `json:"note"`
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Count int64  `json:"count"`
}

type Cleaned struct {
	Freed int64 `json:"freed"`
	Count int64 `json:"count"`
	Kept  int64 `json:"kept"` // files held by running programs
}

// Cleanups counts how much could be regained. It deletes nothing.
func Cleanups() []Cleanup {
	found := []Cleanup{}
	if size, count, known := trash(); known {
		found = append(found, Cleanup{trashID, "Bin", "Once emptied, the files can't be restored.", "", size, count})
	}
	for _, place := range places() {
		size, count := measure(place)
		found = append(found, Cleanup{place.id, place.title, place.note, place.path, size, count})
	}
	return found
}

// Clean deletes the content of one place from the list.
func Clean(id string) (Cleaned, error) {
	if id == trashID {
		size, count, _ := trash()
		return Cleaned{Freed: size, Count: count}, clearTrash()
	}
	index := slices.IndexFunc(places(), func(place place) bool { return place.id == id })
	if index < 0 {
		return Cleaned{}, errors.New("unknown place")
	}
	return clean(places()[index]), nil
}

func clean(place place) Cleaned {
	var result Cleaned
	var emptied []string
	place.each(func(path string, info fs.FileInfo) {
		if os.Remove(path) != nil {
			result.Kept++
			return
		}
		result.Freed += occupied(info)
		result.Count++
		emptied = append(emptied, filepath.Dir(path))
	})
	// Folders that have just become empty. Remove refuses if something is left in them.
	slices.SortFunc(emptied, func(a, b string) int { return len(b) - len(a) })
	for _, directory := range slices.Compact(emptied) {
		for directory != place.path && len(directory) > len(place.path) && os.Remove(directory) == nil {
			directory = filepath.Dir(directory)
		}
	}
	return result
}

func measure(place place) (size, count int64) {
	place.each(func(_ string, info fs.FileInfo) {
		size += occupied(info)
		count++
	})
	return size, count
}

// each gives ordinary files that meet the conditions. It doesn't open links, so it won't leave its place.
func (p place) each(visit func(path string, info fs.FileInfo)) {
	if !filepath.IsAbs(p.path) || p.path == filepath.VolumeName(p.path)+string(filepath.Separator) {
		return
	}
	limit := time.Now().Add(-p.older)
	filepath.WalkDir(p.path, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if path != p.path && elsewhere(info, deviceOf(p.path)) {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() && (p.older == 0 || info.ModTime().Before(limit)) {
			visit(path, info)
		}
		return nil
	})
}
