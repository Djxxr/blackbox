package optimize

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"
)

// Twins is files with the same content.
type Twins struct {
	Size  int64  `json:"size"`
	Files []Copy `json:"files"`
}

type Copy struct {
	Path string    `json:"path"`
	Time time.Time `json:"time"`
}

type Search struct {
	Running bool    `json:"running"`
	Folder  string  `json:"folder"`
	Files   int     `json:"files"`  // looked at
	Left    int64   `json:"left"`   // bytes to compare
	Groups  []Twins `json:"groups"` // from those that take the most
	Wasted  int64   `json:"wasted"` // this much would be freed by leaving one copy of each
	Failure string  `json:"failure"`
	Done    bool    `json:"done"`
}

const (
	worthTwin  = 1 << 20
	sampleSize = 64 << 10
	mostGroups = 200
)

// Files of programs and repositories repeat on purpose. Deleting one copy would break them.
var notOwn = regexp.MustCompile(`(?i)^(appdata|node_modules|\.git|\.cache|\.local|\.config|\.steam|steamapps|site-packages|\.venv|venv|\.cargo|\.rustup|\.gradle|\.m2|\.nuget|go|\.vscode|\.lunarclient|\.minecraft)$`)

// Finder looks for duplicates on request.
type Finder struct {
	mutex  sync.Mutex
	state  Search
	cancel context.CancelFunc
}

func (f *Finder) State() Search {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	state := f.state
	state.Groups = append([]Twins{}, state.Groups...)
	return state
}

// Start searches the user's folder or the given one. On other disks any place outside the system may be chosen.
func (f *Finder) Start(folder string) error {
	if folder == "" {
		folder, _ = os.UserHomeDir()
	}
	folder = filepath.Clean(folder)
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() || !filepath.IsAbs(folder) {
		return errors.New("there is no such folder")
	}
	for _, place := range keptPlaces() {
		if whole := len(place) > 0 && place[len(place)-1:] == wholeMark; whole && (same(place[:len(place)-1], folder) || inside(place[:len(place)-1], folder)) {
			return errors.New("there is nothing to look for in system folders")
		}
	}
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if f.state.Running {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel, f.state = cancel, Search{Running: true, Folder: folder}
	go f.run(ctx, folder)
	return nil
}

func (f *Finder) Stop() {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if f.cancel != nil {
		f.cancel()
	}
}

type candidate struct {
	path string
	info fs.FileInfo
}

func (f *Finder) run(ctx context.Context, folder string) {
	sizes := map[int64][]candidate{}
	seen, device := 0, deviceOf(folder)
	filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			info, err := entry.Info()
			if path != folder && (notOwn.MatchString(entry.Name()) || err != nil || elsewhere(info, device)) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type() != 0 {
			return nil
		}
		info, err := entry.Info()
		if err != nil || info.Size() < worthTwin || occupied(info) == 0 { // a file only in the cloud would have to be downloaded first
			return nil
		}
		sizes[info.Size()] = append(sizes[info.Size()], candidate{path, info})
		if seen++; seen%200 == 0 {
			f.set(func(state *Search) { state.Files = seen })
		}
		return nil
	})
	left := int64(0)
	for size, list := range sizes {
		if len(list) < 2 {
			delete(sizes, size)
			continue
		}
		left += size * int64(len(list))
	}
	f.set(func(state *Search) { state.Files, state.Left = seen, left })
	order := []int64{}
	for size := range sizes {
		order = append(order, size)
	}
	slices.SortFunc(order, func(a, b int64) int { return cmp.Compare(b, a) })
	groups := []Twins{}
	for _, size := range order {
		groups = append(groups, compare(ctx, size, sizes[size])...)
		left -= size * int64(len(sizes[size]))
		f.set(func(state *Search) { state.Left = left })
		if ctx.Err() != nil {
			break
		}
	}
	slices.SortFunc(groups, func(a, b Twins) int { return cmp.Compare(b.wasted(), a.wasted()) })
	f.set(func(state *Search) {
		f.cancel()
		if ctx.Err() != nil && len(groups) == 0 && state.Files == 0 {
			*state = Search{}
			return
		}
		state.Running, state.Done, state.Left = false, true, 0
		for _, group := range groups {
			state.Wasted += group.wasted()
		}
		state.Groups = groups[:min(len(groups), mostGroups)]
	})
}

func (f *Finder) set(change func(*Search)) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	change(&f.state)
}

func (t Twins) wasted() int64 { return t.Size * int64(len(t.Files)-1) }

// compare looks at the beginning and end first, and reads the whole only where those match.
func compare(ctx context.Context, size int64, list []candidate) []Twins {
	split := func(list []candidate, sum func(string) ([32]byte, error)) [][]candidate {
		sums := map[[32]byte][]candidate{}
		for _, one := range list {
			if ctx.Err() != nil {
				return nil
			}
			if value, err := sum(one.path); err == nil {
				sums[value] = append(sums[value], one)
			}
		}
		groups := [][]candidate{}
		for _, group := range sums {
			if len(group) > 1 {
				groups = append(groups, group)
			}
		}
		return groups
	}
	found := []Twins{}
	for _, alike := range split(list, func(path string) ([32]byte, error) { return hash(ctx, path, size, true) }) {
		for _, group := range split(alike, func(path string) ([32]byte, error) { return hash(ctx, path, size, false) }) {
			twins := Twins{Size: size}
			var kept []fs.FileInfo
			for _, one := range group {
				// Not on every file system does a folder listing give the real file number, so it is asked for separately.
				own, err := os.Stat(one.path)
				if err != nil || slices.ContainsFunc(kept, func(info fs.FileInfo) bool { return os.SameFile(info, own) }) {
					continue // a hard link is the same file, so it wastes nothing
				}
				kept = append(kept, own)
				twins.Files = append(twins.Files, Copy{one.path, one.info.ModTime()})
			}
			slices.SortFunc(twins.Files, func(a, b Copy) int { return a.Time.Compare(b.Time) })
			if len(twins.Files) > 1 {
				found = append(found, twins)
			}
		}
	}
	return found
}

func hash(ctx context.Context, path string, size int64, sample bool) ([32]byte, error) {
	var sum [32]byte
	file, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer file.Close()
	digest := sha256.New()
	if sample && size > 2*sampleSize {
		_, err = io.CopyN(digest, file, sampleSize)
		if err == nil {
			if _, err = file.Seek(-sampleSize, io.SeekEnd); err == nil {
				_, err = io.Copy(digest, file)
			}
		}
	} else {
		buffer := make([]byte, 1<<20)
		for err == nil && ctx.Err() == nil {
			var count int
			count, err = file.Read(buffer)
			digest.Write(buffer[:count])
		}
		if errors.Is(err, io.EOF) {
			err = nil
		}
		err = errors.Join(err, ctx.Err())
	}
	return [32]byte(digest.Sum(nil)), err
}

// Remove moves the chosen copies to the bin. It makes sure that at least one of each group stays and that the files haven't changed since comparing.
func (f *Finder) Remove(paths []string, put func(string) error) (int64, error) {
	state := f.State()
	freed := int64(0)
	var failure error
	known := 0
	for _, group := range state.Groups {
		var chosen, left []Copy
		for _, one := range group.Files {
			if slices.Contains(paths, one.Path) {
				chosen = append(chosen, one)
			} else {
				left = append(left, one)
			}
		}
		known += len(chosen)
		if len(chosen) == 0 {
			continue
		}
		fresh := func(one Copy) bool {
			info, err := os.Lstat(one.Path)
			return err == nil && info.Size() == group.Size && info.ModTime().Equal(one.Time)
		}
		if !slices.ContainsFunc(left, fresh) {
			failure = errors.Join(failure, errors.New("at least one copy from each group has to stay"))
			continue
		}
		for _, one := range chosen {
			if !fresh(one) {
				failure = errors.Join(failure, errors.New(filepath.Base(one.Path)+" has changed since the comparison"))
				continue
			}
			if err := put(one.Path); err != nil {
				failure = errors.Join(failure, err)
				continue
			}
			freed += group.Size
			f.forget(one.Path)
		}
	}
	if known != len(paths) {
		failure = errors.Join(failure, errors.New("some of the files weren't on the list"))
	}
	return freed, failure
}

func (f *Finder) forget(path string) {
	f.set(func(state *Search) {
		groups := []Twins{}
		for _, group := range state.Groups {
			kept := Twins{Size: group.Size}
			for _, one := range group.Files {
				if one.Path != path {
					kept.Files = append(kept.Files, one)
				} else {
					state.Wasted -= group.Size
				}
			}
			if len(kept.Files) > 1 {
				groups = append(groups, kept)
			}
		}
		state.Groups = groups
	})
}
