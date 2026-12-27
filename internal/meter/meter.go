// Package meter measures what keeps the computer busy. The system gives counters that grow since boot,
// so each sample is the difference between two readings.
package meter

import (
	"cmp"
	"math"
	"os"
	"slices"
	"time"

	"blackbox/internal/record"
)

const (
	top      = 6                // this many programs from each category are recorded
	longGap  = 15 * time.Second // after a longer gap (sleep) the counters have to start anew
	quietCPU = 2                // per mille below which a program isn't worth recording
	quietIO  = 50               // KB/s
	quietMem = 300              // MB
)

// Volume is a disk or partition with its free and total space in bytes.
type Volume struct {
	Name  string `json:"name"`
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}

// reading is the raw counters of the system at one moment.
type reading struct {
	busy, total       uint64 // processor time in any units, as long as they are the same
	memUsed, memTotal uint64
	diskBusy          map[string]uint64 // milliseconds of work of each disk
	netIn, netOut     uint64
	gpu               uint16
	gpuTemp           uint8
	front             string
	processes         map[processID]process
}

type processID struct {
	pid   uint32
	start uint64 // tells apart a new process that got the number of an old one
}

type process struct {
	name string
	cpu  uint64
	mem  uint64
	io   uint64
}

type Meter struct {
	source   *source
	previous *reading
	at       time.Time
	first    *reading // for working out how much Blackbox itself uses
}

// Self returns Blackbox's average share of the processor (per mille, with a fraction) and its memory in MB.
func (m *Meter) Self() (cpu float64, memory uint64) {
	if m.previous == nil || m.first == nil {
		return 0, 0
	}
	own := func(r *reading) process {
		for id, process := range r.processes {
			if int(id.pid) == os.Getpid() {
				return process
			}
		}
		return process{}
	}
	before, now := own(m.first), own(m.previous)
	if total := m.previous.total - m.first.total; total > 0 {
		cpu = float64(grown(before.cpu, now.cpu)) / float64(total) * 1000
	}
	return cpu, now.mem >> 20
}

func New() *Meter { return &Meter{source: newSource()} }

// Measure returns a sample, or false when there is nothing to compare with yet. `due` is the moment
// at which the sample was supposed to happen: a delay means that the computer was choking.
func (m *Meter) Measure(due time.Time) (record.Sample, bool, error) {
	now := time.Now()
	current, err := m.source.read()
	if err != nil {
		return record.Sample{}, false, err
	}
	previous, elapsed := m.previous, now.Round(0).Sub(m.at.Round(0))
	m.previous, m.at = &current, now
	if m.first == nil {
		m.first = &current
	}
	if previous == nil || elapsed <= 0 || elapsed > longGap {
		return record.Sample{}, false, nil
	}
	sample := compare(*previous, current, elapsed)
	sample.Time = now.UnixMilli()
	sample.Lag = uint16(min(max(now.Sub(due).Milliseconds(), 0), math.MaxUint16))
	return sample, true, nil
}

func compare(before, after reading, elapsed time.Duration) record.Sample {
	seconds := elapsed.Seconds()
	total := float64(after.total - before.total)
	sample := record.Sample{
		CPU: permille(float64(grown(before.busy, after.busy)), total),
		Mem: permille(float64(after.memUsed), float64(after.memTotal)),
		GPU: after.gpu, GPUTemp: after.gpuTemp, Front: after.front,
		NetIn:  uint32(float64(grown(before.netIn, after.netIn)) / 1024 / seconds),
		NetOut: uint32(float64(grown(before.netOut, after.netOut)) / 1024 / seconds),
	}
	for disk, busy := range after.diskBusy {
		if old, known := before.diskBusy[disk]; known {
			sample.Disk = max(sample.Disk, permille(float64(grown(old, busy)), float64(elapsed.Milliseconds())))
		}
	}

	type usage struct{ cpu, mem, io uint64 }
	used := map[string]usage{}
	for id, now := range after.processes {
		sum := used[now.name]
		sum.mem += now.mem
		// A process that has only just appeared used everything in this interval.
		old := before.processes[id]
		sum.cpu += grown(old.cpu, now.cpu)
		sum.io += grown(old.io, now.io)
		used[now.name] = sum
	}
	all := make([]record.Proc, 0, len(used))
	for name, sum := range used {
		all = append(all, record.Proc{
			Name: name,
			CPU:  permille(float64(sum.cpu), total),
			Mem:  uint32(sum.mem >> 20),
			Disk: uint32(float64(sum.io) / 1024 / seconds),
		})
	}
	sample.Procs = heaviest(all)
	return sample
}

// heaviest picks the programs that stand out in anything.
func heaviest(all []record.Proc) []record.Proc {
	chosen := map[string]record.Proc{}
	for _, by := range []struct {
		value func(record.Proc) uint32
		quiet uint32
	}{
		{func(p record.Proc) uint32 { return uint32(p.CPU) }, quietCPU},
		{func(p record.Proc) uint32 { return p.Disk }, quietIO},
		{func(p record.Proc) uint32 { return p.Mem }, quietMem},
	} {
		slices.SortFunc(all, func(a, b record.Proc) int {
			return cmp.Or(cmp.Compare(by.value(b), by.value(a)), cmp.Compare(a.Name, b.Name))
		})
		for _, proc := range all[:min(top, len(all))] {
			if by.value(proc) >= by.quiet {
				chosen[proc.Name] = proc
			}
		}
	}
	result := make([]record.Proc, 0, len(chosen))
	for _, proc := range chosen {
		result = append(result, proc)
	}
	slices.SortFunc(result, func(a, b record.Proc) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(a.Name, b.Name))
	})
	return result
}

// grown protects against a counter that was reset or disappeared together with its device.
func grown(before, after uint64) uint64 {
	if after < before {
		return 0
	}
	return after - before
}

func permille(part, whole float64) uint16 {
	if whole <= 0 {
		return 0
	}
	return uint16(math.Round(min(max(part/whole, 0), 1) * 1000))
}
