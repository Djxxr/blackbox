package meter

import (
	"cmp"
	"slices"
	"sync"
	"time"
)

// ID points to one process. The number alone isn't enough, because the system hands out the same numbers again.
type ID struct {
	PID   uint32 `json:"pid"`
	Start uint64 `json:"start"`
}

// Group is a program with all its processes.
type Group struct {
	Name string `json:"name"`
	CPU  uint16 `json:"cpu"`  // per mille of the whole processor
	Mem  uint32 `json:"mem"`  // MB
	Disk uint32 `json:"disk"` // KB/s
	IDs  []ID   `json:"-"`
}

const firstLook = 500 * time.Millisecond

// Watch counts the use of all programs on request. It works only while someone looks at the list.
type Watch struct {
	mutex    sync.Mutex
	source   *source
	previous *reading
	at       time.Time
}

func NewWatch() *Watch { return &Watch{source: programsOnly()} }

func (w *Watch) Groups() ([]Group, error) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if w.previous == nil || time.Since(w.at) > longGap {
		first, err := w.source.read()
		if err != nil {
			return nil, err
		}
		w.previous, w.at = &first, time.Now()
		time.Sleep(firstLook)
	}
	current, err := w.source.read()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	groups := gather(*w.previous, current, now.Sub(w.at))
	w.previous, w.at = &current, now
	return groups, nil
}

func gather(before, after reading, elapsed time.Duration) []Group {
	total := float64(after.total - before.total)
	type usage struct {
		cpu, mem, io uint64
		ids          []ID
	}
	used := map[string]*usage{}
	for id, now := range after.processes {
		sum := used[now.name]
		if sum == nil {
			sum = &usage{}
			used[now.name] = sum
		}
		old := before.processes[id]
		sum.cpu += grown(old.cpu, now.cpu)
		sum.io += grown(old.io, now.io)
		sum.mem += now.mem
		sum.ids = append(sum.ids, ID{id.pid, id.start})
	}
	groups := make([]Group, 0, len(used))
	for name, sum := range used {
		groups = append(groups, Group{name, permille(float64(sum.cpu), total), uint32(sum.mem >> 20), uint32(float64(sum.io) / 1024 / max(elapsed.Seconds(), 0.001)), sum.ids})
	}
	slices.SortFunc(groups, func(a, b Group) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(b.Mem, a.Mem), cmp.Compare(a.Name, b.Name))
	})
	return groups
}

// Running looks among the processes measured last for those with the given names.
func (m *Meter) Running(names map[string]bool) map[string][]ID {
	found := map[string][]ID{}
	if m.previous == nil {
		return found
	}
	for id, process := range m.previous.processes {
		if names[process.name] {
			found[process.name] = append(found[process.name], ID{id.pid, id.start})
		}
	}
	return found
}

// Names gives the names of running processes.
func (w *Watch) Names() (map[uint32]string, error) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	current, err := w.source.read()
	if err != nil {
		return nil, err
	}
	names := make(map[uint32]string, len(current.processes))
	for id, process := range current.processes {
		names[id.pid] = process.name
	}
	return names, nil
}
