// Package slow finds the moments when the computer was choking and says what kept it busy then.
package slow

import (
	"blackbox/internal/record"
)

const (
	cpuLimit    = 920 // per mille
	memoryLimit = 940
	diskLimit   = 950
	joinGap     = 12_000 // milliseconds, a shorter gap doesn't end the episode
)

// Limits says where a freeze begins. Everything in milliseconds.
type Limits struct {
	Lag      int64 // a delay of a sample that means something
	Shortest int64 // shorter bursts are ordinary work
	Stutter  int64 // a delay this long counts even on its own
}

// For turns the sensitivity from settings into thresholds.
func For(sensitivity string) Limits {
	switch sensitivity {
	case "low":
		return Limits{1_000, 20_000, 3_000}
	case "high":
		return Limits{250, 5_000, 800}
	}
	return Limits{500, 8_000, 1_500}
}

type Reason string

const (
	CPU    Reason = "cpu"
	Memory Reason = "memory"
	Disk   Reason = "disk"
	Lag    Reason = "lag"
)

// Episode is one slow period. Culprit is the program that used most of what was in short supply.
// It is a measurement, not a verdict: it may just have been doing its job when something else was to blame.
type Episode struct {
	From    int64  `json:"from"`
	To      int64  `json:"to"`
	Reason  Reason `json:"reason"`
	Culprit string `json:"culprit,omitempty"`
	Share   uint32 `json:"share,omitempty"` // per mille of the processor, MB of memory or KB/s of the disk
	Front   string `json:"front,omitempty"` // what was on the screen then
	Lag     int64  `json:"lag"`             // the longest delay of a sample in milliseconds
}

// Finder looks at samples one by one. Without given thresholds it uses the ordinary ones.
type Finder struct {
	Limits  Limits
	found   []Episode
	current *run
}

type run struct {
	from, last, worst int64
	samples           int
	reasons           map[Reason]int
	fronts            map[string]int
	cpu, memory, disk map[string]uint64
}

func (f *Finder) Add(sample record.Sample) {
	if f.Limits == (Limits{}) {
		f.Limits = For("normal")
	}
	reasons := reasonsOf(sample, f.Limits.Lag)
	if f.current != nil && sample.Time-f.current.last > joinGap {
		f.close()
	}
	if len(reasons) == 0 {
		return
	}
	if f.current == nil {
		f.current = &run{
			from: sample.Time, reasons: map[Reason]int{}, fronts: map[string]int{},
			cpu: map[string]uint64{}, memory: map[string]uint64{}, disk: map[string]uint64{},
		}
	}
	current := f.current
	current.last = sample.Time
	current.samples++
	current.worst = max(current.worst, int64(sample.Lag))
	for _, reason := range reasons {
		current.reasons[reason]++
	}
	current.fronts[sample.Front]++
	for _, proc := range sample.Procs {
		current.cpu[proc.Name] += uint64(proc.CPU)
		current.memory[proc.Name] += uint64(proc.Mem)
		current.disk[proc.Name] += uint64(proc.Disk)
	}
}

// Episodes ends the search and returns the result, possibly empty but never nil: the window reads it as a list.
func (f *Finder) Episodes() []Episode {
	f.close()
	return append([]Episode{}, f.found...)
}

func (f *Finder) close() {
	current := f.current
	f.current = nil
	if current == nil || current.last-current.from < f.Limits.Shortest && current.worst < f.Limits.Stutter {
		return
	}
	episode := Episode{From: current.from, To: current.last, Lag: current.worst, Reason: most([]Reason{Memory, Disk, CPU, Lag}, current.reasons)}
	episode.Front, _ = largest(current.fronts)
	used := map[Reason]map[string]uint64{CPU: current.cpu, Lag: current.cpu, Memory: current.memory, Disk: current.disk}[episode.Reason]
	name, sum := largest(used)
	episode.Culprit, episode.Share = name, uint32(sum/uint64(current.samples))
	f.found = append(f.found, episode)
}

func reasonsOf(sample record.Sample, lag int64) []Reason {
	var reasons []Reason
	if sample.CPU >= cpuLimit {
		reasons = append(reasons, CPU)
	}
	if sample.Mem >= memoryLimit {
		reasons = append(reasons, Memory)
	}
	if sample.Disk >= diskLimit {
		reasons = append(reasons, Disk)
	}
	if int64(sample.Lag) >= lag {
		reasons = append(reasons, Lag)
	}
	return reasons
}

// most picks the most frequent reason, and in a tie the one earlier on the list.
func most(order []Reason, counts map[Reason]int) Reason {
	best := order[0]
	for _, reason := range order {
		if counts[reason] > counts[best] {
			best = reason
		}
	}
	return best
}

func largest[N int | uint64](sums map[string]N) (string, N) {
	var name string
	var sum N
	for candidate, value := range sums {
		if value > sum || value == sum && candidate < name {
			name, sum = candidate, value
		}
	}
	return name, sum
}
