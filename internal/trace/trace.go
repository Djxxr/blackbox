// Package trace catches a freeze in the act: for a few minutes it measures what blocked the computer and gives the name.
//
// On Windows it listens to kernel events (ETW), which LatencyMon uses too: how long driver routines (DPC and ISR) took
// and how long requests to disks waited. On Linux it reads PSI, the kernel's own measure, and programs blocked on the disk.
// It changes nothing and ends by itself.
package trace

import (
	"cmp"
	"slices"
	"time"
)

const Command = "trace"

// Minutes is the allowed lengths of a recording.
var Minutes = []int{1, 5, 15}

// Driver is a driver and how long it occupied the processor.
type Driver struct {
	Name    string  `json:"name"`
	Count   int64   `json:"count"`
	Longest float64 `json:"longest"` // milisekundy
	Share   float64 `json:"share"`   // percent of the time of one core
	Late    int     `json:"late"`    // how many times it went over a millisecond
}

// Disk is a disk and the waiting for its answer.
type Disk struct {
	Name    string  `json:"name"`
	Count   int64   `json:"count"`
	Longest float64 `json:"longest"`
	Average float64 `json:"average"`
	Late    int     `json:"late"`    // answers longer than 100 ms
	Program string  `json:"program"` // who waited the longest
}

// Program is a program that waited, on Linux.
type Program struct {
	Name  string  `json:"name"`
	Waits float64 `json:"waits"` // seconds in the state of being blocked on the disk
}

// Stall is a moment when the computer really stopped: a sample that was supposed to come after a few milliseconds was much later.
type Stall struct {
	At   time.Time `json:"at"`
	Took float64   `json:"took"` // milisekundy
	With []string  `json:"with"` // what was going on then, from the longest
}

type Report struct {
	At       time.Time `json:"at"`
	Seconds  float64   `json:"seconds"`
	Drivers  []Driver  `json:"drivers"`
	Disks    []Disk    `json:"disks"`
	Programs []Program `json:"programs"`
	Stalls   []Stall   `json:"stalls"`
	Lost     int64     `json:"lost"` // events the system didn't manage to pass on
	Problem  string    `json:"problem"`
	Verdict  Verdict   `json:"verdict"`
}

// Verdict is the conclusion. Facts are measured, Guess is an assumption.
type Verdict struct {
	Title string   `json:"title"`
	Facts []string `json:"facts"`
	Guess string   `json:"guess"`
	Steps []string `json:"steps"`
}

const (
	stallFrom  = 80.0 // ms, shorter ones can't be seen
	lateDriver = 1.0  // ms, a DPC may take this long by Microsoft's guidelines, with a large margin
	badDriver  = 4.0
	lateDisk   = 100.0
	badDisk    = 500.0
	mostListed = 15
	mostStalls = 40
	mostWith   = 3
	mostKept   = 4096
	nearby     = 30 * time.Millisecond
)

// event is one long action, a candidate for the culprit.
type event struct {
	from, to time.Time
	name     string
}

// collector gathers events during the recording.
type collector struct {
	began    time.Time
	drivers  map[string]*Driver
	busy     map[string]float64
	disks    map[string]*Disk
	waited   map[string]float64
	programs map[string]float64
	stalls   []Stall
	long     []event
}

func newCollector(now time.Time) *collector {
	return &collector{began: now, drivers: map[string]*Driver{}, busy: map[string]float64{}, disks: map[string]*Disk{}, waited: map[string]float64{}, programs: map[string]float64{}}
}

func milliseconds(length time.Duration) float64 { return float64(length) / float64(time.Millisecond) }

func (c *collector) keep(one event) {
	if len(c.long) < mostKept {
		c.long = append(c.long, one)
	}
}

func (c *collector) driver(name string, end time.Time, length time.Duration) {
	one := c.drivers[name]
	if one == nil {
		one = &Driver{Name: name}
		c.drivers[name] = one
	}
	took := milliseconds(length)
	one.Count++
	one.Longest = max(one.Longest, took)
	c.busy[name] += took
	if took >= lateDriver {
		one.Late++
		c.keep(event{end.Add(-length), end, "driver " + name})
	}
}

func (c *collector) disk(name, program string, end time.Time, length time.Duration) {
	one := c.disks[name]
	if one == nil {
		one = &Disk{Name: name}
		c.disks[name] = one
	}
	took := milliseconds(length)
	one.Count++
	if took > one.Longest {
		one.Longest, one.Program = took, program
	}
	c.waited[name] += took
	if took >= lateDisk {
		one.Late++
		text := "disk " + name
		if program != "" {
			text += " (waiting: " + program + ")"
		}
		c.keep(event{end.Add(-length), end, text})
	}
}

func (c *collector) stall(from, to time.Time) {
	if len(c.stalls) < mostStalls {
		c.stalls = append(c.stalls, Stall{At: from, Took: milliseconds(to.Sub(from)), With: []string{}})
	}
}

func (c *collector) report(now time.Time) Report {
	seconds := now.Sub(c.began).Seconds()
	report := Report{At: c.began, Seconds: seconds, Drivers: []Driver{}, Disks: []Disk{}, Programs: []Program{}, Stalls: c.stalls}
	if report.Stalls == nil {
		report.Stalls = []Stall{}
	}
	for name, one := range c.drivers {
		one.Share = c.busy[name] / (seconds * 10)
		report.Drivers = append(report.Drivers, *one)
	}
	for name, one := range c.disks {
		one.Average = c.waited[name] / float64(one.Count)
		report.Disks = append(report.Disks, *one)
	}
	for name, waits := range c.programs {
		report.Programs = append(report.Programs, Program{name, waits})
	}
	slices.SortFunc(report.Drivers, func(a, b Driver) int { return cmp.Or(cmp.Compare(b.Longest, a.Longest), cmp.Compare(a.Name, b.Name)) })
	slices.SortFunc(report.Disks, func(a, b Disk) int { return cmp.Compare(b.Longest, a.Longest) })
	slices.SortFunc(report.Programs, func(a, b Program) int { return cmp.Compare(b.Waits, a.Waits) })
	report.Drivers = report.Drivers[:min(len(report.Drivers), mostListed)]
	report.Programs = report.Programs[:min(len(report.Programs), mostListed)]
	for i := range report.Stalls {
		stall := &report.Stalls[i]
		end := stall.At.Add(time.Duration(stall.Took * float64(time.Millisecond)))
		shared := map[string]time.Duration{}
		for _, one := range c.long {
			from, to := one.from, one.to
			if from.Before(stall.At.Add(-nearby)) {
				from = stall.At.Add(-nearby)
			}
			if to.After(end.Add(nearby)) {
				to = end.Add(nearby)
			}
			if to.After(from) {
				shared[one.name] += to.Sub(from)
			}
		}
		for name, length := range shared {
			if milliseconds(length) >= stall.Took/5 { // a trifle at the same time isn't a reason yet
				stall.With = append(stall.With, name)
			}
		}
		slices.SortFunc(stall.With, func(a, b string) int { return cmp.Or(cmp.Compare(shared[b], shared[a]), cmp.Compare(a, b)) })
		stall.With = stall.With[:min(len(stall.With), mostWith)]
	}
	report.Verdict = report.judge()
	return report
}
