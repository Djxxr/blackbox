package optimize

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	deepest   = 9         // deeper folders count only in the sum of the higher one
	worthShow = 100 << 20 // smaller folders aren't worth showing
	mostFiles = 30
	bigFile   = 200 << 20
)

// Folder is a folder with the size of its whole content, or a large file.
type Folder struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	File   bool   `json:"file,omitempty"`
	Free   int64  `json:"free,omitempty"`   // how much of it is cache that can be given up
	Locked bool   `json:"locked,omitempty"` // can't be deleted from here
	Label
	Before   *int64    `json:"before,omitempty"` // the size in the previous scan
	Children []*Folder `json:"children"`
}

type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Kind   Kind   `json:"kind"`
	Locked bool   `json:"locked"`
}

// Spare is the cache of one program that can be given up.
type Spare struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Note  string   `json:"note"`
	Size  int64    `json:"size"`
	Paths []string `json:"paths"`
	Close []string `json:"close"` // programs that have to be closed first
	sizes []int64
}

// Growth is a folder that has grown since the previous scan.
type Growth struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	More int64  `json:"more"`
}

type Scan struct {
	Running bool      `json:"running"`
	Started time.Time `json:"started"`
	Took    int64     `json:"took"`    // milisekundy
	Files   int64     `json:"files"`   // how many files have been counted already
	Size    int64     `json:"size"`    // how much they take
	Current string    `json:"current"` // what is being read right now
	Skipped int64     `json:"skipped"` // folders that couldn't be accessed
	Volume  string    `json:"volume"`
	Since   time.Time `json:"since"` // date of the scan it is compared with
	Root    *Folder   `json:"root"`
	Biggest []File    `json:"biggest"`
	Grown   []Growth  `json:"grown"`

	Kinds  map[Kind]int64 `json:"kinds"` // what takes how much
	Spares []Spare        `json:"spares"`
}

// Storage counts what takes up the disk. It only reads, and works only when someone asks for it.
type Storage struct {
	Directory string // sizes from previous scans are here, empty means no comparison

	mutex  sync.Mutex
	state  Scan
	cancel context.CancelFunc
	labels *labels // only in tests
}

func (s *Storage) State() Scan {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	state := s.state
	state.Biggest = append([]File{}, state.Biggest...)
	state.Grown = append([]Growth{}, state.Grown...)
	state.Spares = append([]Spare{}, state.Spares...)
	return state
}

// Start begins a scan of a disk. Empty text means the system one.
func (s *Storage) Start(volume string) error {
	if volume == "" {
		volume = systemRoot()
	}
	if !slices.Contains(Volumes(), volume) {
		return errors.New("this disk is no longer here")
	}
	return s.start(volume)
}

func (s *Storage) start(path string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.state.Running {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.state = Scan{Running: true, Started: time.Now(), Volume: path}
	go s.run(ctx, path)
	return nil
}

func (s *Storage) Stop() {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *Storage) run(ctx context.Context, path string) {
	started := time.Now()
	known := s.labels
	if known == nil {
		known = knownPlaces()
	}
	walker := &walker{ctx: ctx, device: deviceOf(path), slots: make(chan struct{}, walkers), kept: keptPlaces(), labels: known, kinds: map[Kind]int64{}}
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				s.mutex.Lock()
				s.state.Files, s.state.Size = walker.files.Load(), walker.size.Load()
				if current, ok := walker.current.Load().(string); ok {
					s.state.Current = current
				}
				s.mutex.Unlock()
			}
		}
	}()
	root := walker.walk(path, 0, Label{})
	close(done)
	slices.SortFunc(walker.biggest, func(a, b File) int { return cmp.Compare(b.Size, a.Size) })
	stopped := ctx.Err() != nil
	var since time.Time
	var grown []Growth
	if !stopped && s.Directory != "" {
		since, grown = compareScan(s.Directory, path, root)
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	if stopped {
		s.state = Scan{}
		return
	}
	s.state = Scan{Started: s.state.Started, Took: time.Since(started).Milliseconds(), Files: walker.files.Load(), Size: root.Size, Skipped: walker.skipped.Load(), Volume: path,
		Root: root, Biggest: walker.biggest[:min(len(walker.biggest), mostFiles)], Since: since, Grown: grown, Kinds: walker.kinds, Spares: gather(walker.spares)}
}

const walkers = 12 // an SSD gives lists of files much faster when asked for several at once

type walker struct {
	ctx                  context.Context
	device               uint64
	slots                chan struct{}
	kept                 []string
	files, skipped, size atomic.Int64
	current              atomic.Value
	mutex                sync.Mutex
	biggest              []File
	labels               *labels
	kinds                map[Kind]int64
	spares               []foundSpare
}

type foundSpare struct {
	spare
	path string
	size int64
}

func (w *walker) walk(path string, depth int, above Label) *Folder {
	label, cache := w.labels.of(path, above)
	folder := &Folder{Name: filepath.Base(path), Path: path, Children: []*Folder{}, Label: label, Locked: label.locked() || keeps(w.kept, path)}
	if w.ctx.Err() != nil {
		return folder
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		w.skipped.Add(1)
	}
	if depth < 4 {
		w.current.Store(path)
	}
	var waiting sync.WaitGroup
	var mutex sync.Mutex
	join := func(child *Folder) {
		mutex.Lock()
		defer mutex.Unlock()
		folder.Size += child.Size
		folder.Free += child.Free
		if depth < deepest && child.Size >= worthShow {
			folder.Children = append(folder.Children, child)
		}
	}
	count, total, small := int64(0), int64(0), int64(0)
	for _, entry := range entries {
		// Links lead elsewhere, so they would count the same thing twice or round and round.
		if kind := entry.Type(); kind != 0 && !kind.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(path, entry.Name())
		if entry.IsDir() {
			if elsewhere(info, w.device) {
				continue
			}
			select {
			case w.slots <- struct{}{}:
				waiting.Add(1)
				go func() {
					defer func() { <-w.slots; waiting.Done() }()
					join(w.walk(full, depth+1, label))
				}()
			default: // everyone is busy, so this one does it itself
				join(w.walk(full, depth+1, label))
			}
			continue
		}
		size := occupied(info)
		count++
		total += size
		if size < worthShow {
			small += size
			continue
		}
		about, _ := w.labels.of(full, label)
		locked := about.locked() || keeps(w.kept, full)
		w.count(about.Kind, size)
		join(&Folder{Name: entry.Name(), Path: full, Size: size, File: true, Locked: locked, Label: about, Children: []*Folder{}})
		mutex.Lock()
		folder.Size -= size // the sum of the whole folder adds it
		mutex.Unlock()
		if size >= bigFile {
			w.mutex.Lock()
			w.biggest = append(w.biggest, File{full, size, about.Kind, locked})
			w.mutex.Unlock()
		}
	}
	w.files.Add(count)
	w.size.Add(total)
	w.count(label.Kind, small)
	waiting.Wait()
	folder.Size += total
	if label.Kind == Cache {
		folder.Free = folder.Size
	}
	if cache != nil && folder.Size > 0 {
		w.mutex.Lock()
		w.spares = append(w.spares, foundSpare{*cache, path, folder.Size})
		w.mutex.Unlock()
	}
	slices.SortFunc(folder.Children, func(a, b *Folder) int { return cmp.Compare(b.Size, a.Size) })
	return folder
}

func (w *walker) count(kind Kind, size int64) {
	if kind == Hub {
		kind = Unknown
	}
	w.mutex.Lock()
	w.kinds[kind] += size
	w.mutex.Unlock()
}

const worthFree = 20 << 20

// gather joins the caches of the same program into one item.
func gather(found []foundSpare) []Spare {
	list := []Spare{}
	for _, one := range found {
		at := slices.IndexFunc(list, func(known Spare) bool { return known.ID == one.id })
		if at < 0 {
			list = append(list, Spare{ID: one.id, Title: one.title, Note: one.note, Close: append([]string{}, one.close...)})
			at = len(list) - 1
		}
		list[at].Size += one.size
		list[at].Paths = append(list[at].Paths, one.path)
		list[at].sizes = append(list[at].sizes, one.size)
	}
	list = slices.DeleteFunc(list, func(one Spare) bool { return one.Size < worthFree })
	slices.SortFunc(list, func(a, b Spare) int { return cmp.Compare(b.Size, a.Size) })
	return list
}

// Has says whether a path belongs to the last scan. The window may ask to open only such places.
func (s *Storage) Has(path string) bool {
	state := s.State()
	if state.Root == nil || path != filepath.Clean(path) {
		return false
	}
	return path == state.Root.Path || inside(state.Root.Path, path)
}

func inside(folder, path string) bool {
	folder = strings.TrimSuffix(folder, string(filepath.Separator)) + string(filepath.Separator)
	if len(path) <= len(folder) {
		return false
	}
	if caseless {
		return strings.EqualFold(path[:len(folder)], folder)
	}
	return strings.HasPrefix(path, folder)
}

func same(a, b string) bool { return a == b || caseless && strings.EqualFold(a, b) }

// keeps says whether a place is part of the system: itself, something inside it, or a folder that contains it.
func keeps(kept []string, path string) bool {
	return slices.ContainsFunc(kept, func(place string) bool {
		whole := strings.HasSuffix(place, wholeMark) // the whole content, not just the folder itself
		place = strings.TrimSuffix(place, wholeMark)
		return same(place, path) || inside(path, place) || whole && inside(place, path)
	})
}

const wholeMark = "|"

// Remove moves a file or folder from the scan to the bin and corrects the sums.
func (s *Storage) Remove(path string, put func(string) error) error {
	if !s.Has(path) {
		return errors.New("this wasn't in the scan")
	}
	folder := seek(s.State().Root, path)
	switch {
	case keeps(keptPlaces(), path) || folder == nil || folder.Kind == System || folder.Kind == Hub:
		return errors.New("this is part of the system or a folder shared by many programs, so Blackbox doesn't delete it")
	case folder.Kind == Program:
		return errors.New("this is an installed program. Remove it in Apps or wherever it came from")
	}
	if err := put(path); err != nil {
		return err
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.state.Root != nil {
		s.state.Root = without(s.state.Root, path)
		s.state.Size = s.state.Root.Size
	}
	s.state.Kinds = less(s.state.Kinds, folder.Kind, folder.Size)
	s.state.Spares = slices.DeleteFunc(slices.Clone(s.state.Spares), func(one Spare) bool {
		return slices.ContainsFunc(one.Paths, func(at string) bool { return same(at, path) || inside(path, at) })
	})
	gone := func(one string) bool { return same(one, path) || inside(path, one) }
	s.state.Biggest = slices.DeleteFunc(slices.Clone(s.state.Biggest), func(file File) bool { return gone(file.Path) })
	s.state.Grown = slices.DeleteFunc(slices.Clone(s.state.Grown), func(growth Growth) bool { return gone(growth.Path) })
	return nil
}

func seek(folder *Folder, path string) *Folder {
	for folder != nil && !same(folder.Path, path) {
		at := slices.IndexFunc(folder.Children, func(child *Folder) bool { return same(child.Path, path) || inside(child.Path, path) })
		if at < 0 {
			return nil
		}
		folder = folder.Children[at]
	}
	return folder
}

func less(kinds map[Kind]int64, kind Kind, size int64) map[Kind]int64 {
	copied := maps.Clone(kinds)
	if copied != nil {
		copied[kind] = max(0, copied[kind]-size)
	}
	return copied
}

// without returns a new tree, because the old one may be on its way to the window right now.
func without(folder *Folder, path string) *Folder {
	copied := *folder
	copied.Children = []*Folder{}
	for _, child := range folder.Children {
		switch {
		case same(child.Path, path):
			copied.Size -= child.Size
			copied.Free -= child.Free
		case inside(child.Path, path):
			next := without(child, path)
			copied.Size -= child.Size - next.Size
			copied.Free -= child.Free - next.Free
			copied.Children = append(copied.Children, next)
		default:
			copied.Children = append(copied.Children, child)
		}
	}
	return &copied
}

/* Comparing with previous scans */

const (
	scansFile   = "scans.json"
	keepScans   = 6
	enoughApart = 12 * time.Hour
	worthGrown  = 100 << 20
	mostGrown   = 12
)

type oldScan struct {
	At      time.Time        `json:"at"`
	Folders map[string]int64 `json:"folders"`
}

func compareScan(directory, volume string, root *Folder) (time.Time, []Growth) {
	path := filepath.Join(directory, scansFile)
	scans := map[string][]oldScan{}
	if content, err := os.ReadFile(path); err == nil {
		json.Unmarshal(content, &scans)
	}
	now := oldScan{At: time.Now(), Folders: map[string]int64{}}
	var collect func(*Folder)
	collect = func(folder *Folder) {
		if !folder.File {
			now.Folders[folder.Path] = folder.Size
		}
		for _, child := range folder.Children {
			collect(child)
		}
	}
	collect(root)

	list := scans[volume]
	at := -1
	for i, scan := range list { // the newest one that is old enough for the comparison to mean something
		if now.At.Sub(scan.At) >= enoughApart {
			at = i
		}
	}
	grown := []Growth{}
	var since time.Time
	if at >= 0 {
		since = list[at].At
		var mark func(*Folder) bool
		mark = func(folder *Folder) bool { // true when the growth is already visible in one of the children
			before, known := list[at].Folders[folder.Path]
			if known {
				folder.Before = &before
			}
			deeper := int64(0)
			for _, child := range folder.Children {
				if child.File {
					continue
				}
				if old, was := list[at].Folders[child.Path]; was || known {
					deeper = max(deeper, child.Size-old)
				}
				mark(child)
			}
			more := folder.Size - before
			if known && more >= worthGrown && deeper < more*4/5 { // points to the deepest place, not the whole disk
				grown = append(grown, Growth{folder.Path, folder.Size, more})
			} else if !known && folder != root && folder.Size >= worthGrown && deeper < folder.Size*4/5 {
				if _, parent := list[at].Folders[filepath.Dir(folder.Path)]; parent {
					grown = append(grown, Growth{folder.Path, folder.Size, folder.Size})
				}
			}
			return known
		}
		mark(root)
		slices.SortFunc(grown, func(a, b Growth) int { return cmp.Compare(b.More, a.More) })
		grown = grown[:min(len(grown), mostGrown)]
	}
	if len(list) == 0 || now.At.Sub(list[len(list)-1].At) >= enoughApart {
		list = append(list, now)
	} else {
		list[len(list)-1] = now
	}
	scans[volume] = list[max(0, len(list)-keepScans):]
	if content, err := json.Marshal(scans); err == nil && os.WriteFile(path+".new", content, 0o600) == nil {
		os.Rename(path+".new", path)
	}
	return since, grown
}
