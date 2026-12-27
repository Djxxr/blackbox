package optimize

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Freed to wynik zwalniania cache.
type Freed struct {
	Freed    int64    `json:"freed"`
	Kept     int64    `json:"kept"` // rzeczy, które ktoś właśnie trzyma otwarte
	Failures []string `json:"failures"`
}

const asideName = " (Blackbox)"

// Free przenosi do kosza cache wybranych programów. Bierze tylko to, co znalazł skan. running mówi, co teraz działa.
func (s *Storage) Free(ids []string, running func() map[string]bool, put func(string) error) (Freed, error) {
	result := Freed{Failures: []string{}}
	known := s.State().Spares
	if len(ids) == 0 || slices.ContainsFunc(ids, func(id string) bool {
		return !slices.ContainsFunc(known, func(one Spare) bool { return one.ID == id })
	}) {
		return result, errors.New("tego nie było w skanie")
	}
	names := running()
	for _, one := range known {
		if !slices.Contains(ids, one.ID) {
			continue
		}
		if one.Busy(names) {
			result.Failures = append(result.Failures, one.Title+": najpierw zamknij program")
			continue
		}
		var moved int64
		for i, path := range one.Paths {
			freed, kept, err := setAside(path, put)
			if err != nil {
				result.Failures = append(result.Failures, one.Title+": "+err.Error())
			}
			if kept > 0 {
				result.Kept += kept
			}
			freed = min(freed, one.sizes[i])
			moved += freed
			s.shrink(path, freed)
		}
		result.Freed += moved
		s.mutex.Lock()
		s.state.Kinds = less(s.state.Kinds, Cache, moved)
		s.state.Spares = slices.DeleteFunc(slices.Clone(s.state.Spares), func(gone Spare) bool { return gone.ID == one.ID })
		s.mutex.Unlock()
	}
	return result, nil
}

// Busy mówi, czy działa program, który trzyma ten cache.
func (s Spare) Busy(names map[string]bool) bool {
	return slices.ContainsFunc(s.Close, func(name string) bool { return names[strings.TrimSuffix(strings.ToLower(name), ".exe")] })
}

// setAside przekłada zawartość do osobnego folderu obok i dopiero jego oddaje do kosza. Dzięki temu otwarte pliki zostają na miejscu,
// a sam katalog dalej istnieje, więc program nie zauważy różnicy.
func setAside(path string, put func(string) error) (size, kept int64, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	if !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
		return 0, 0, errors.New("to miejsce zmieniło się od czasu skanu")
	}
	entries, err := os.ReadDir(path)
	if err != nil || len(entries) == 0 {
		return 0, 0, err
	}
	aside := path + asideName
	for i := 2; ; i++ {
		if err = os.Mkdir(aside, 0o700); err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) || i > 50 {
			return 0, 0, err
		}
		aside = fmt.Sprintf("%s%s %d", path, asideName, i)
	}
	moved := []string{}
	for _, entry := range entries {
		if os.Rename(filepath.Join(path, entry.Name()), filepath.Join(aside, entry.Name())) == nil {
			moved = append(moved, entry.Name())
		} else {
			kept++
		}
	}
	if len(moved) == 0 {
		return 0, kept, os.Remove(aside)
	}
	size, _ = measure(place{path: aside})
	if err := put(aside); err != nil {
		var failures []error
		for _, name := range moved { // kosz odmówił, więc wszystko wraca na miejsce
			failures = append(failures, os.Rename(filepath.Join(aside, name), filepath.Join(path, name)))
		}
		os.Remove(aside)
		return 0, kept, errors.Join(append([]error{err}, failures...)...)
	}
	return size, kept, nil
}

// shrink poprawia sumy po zwolnieniu. Drzewo jest nowe, bo stare może być właśnie wysyłane do okna.
func (s *Storage) shrink(path string, by int64) {
	if by <= 0 {
		return
	}
	var smaller func(*Folder) *Folder
	smaller = func(folder *Folder) *Folder {
		if !same(folder.Path, path) && !inside(folder.Path, path) {
			return folder
		}
		copied := *folder
		copied.Size, copied.Free = max(0, copied.Size-by), max(0, copied.Free-by)
		copied.Children = []*Folder{}
		for _, child := range folder.Children {
			if !inside(path, child.Path) { // środek cache właśnie zniknął
				copied.Children = append(copied.Children, smaller(child))
			}
		}
		return &copied
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.state.Root != nil {
		s.state.Root = smaller(s.state.Root)
		s.state.Size = s.state.Root.Size
	}
}
