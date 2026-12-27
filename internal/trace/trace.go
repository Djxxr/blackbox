// Package trace łapie freeze na gorącym uczynku: przez parę minut mierzy, co blokowało komputer, i podaje nazwę.
//
// Na Windowsie słucha zdarzeń jądra (ETW), z których korzysta też LatencyMon: ile trwały procedury sterowników (DPC i ISR)
// i ile czekały zapytania do dysków. Na Linuksie czyta PSI, czyli własną miarę jądra, oraz programy zablokowane na dysku.
// Nic nie zmienia i sam się kończy.
package trace

import (
	"cmp"
	"slices"
	"time"
)

const Command = "trace"

// Minutes to dozwolone długości nagrania.
var Minutes = []int{1, 5, 15}

// Driver to sterownik i to, jak długo zajmował procesor.
type Driver struct {
	Name    string  `json:"name"`
	Count   int64   `json:"count"`
	Longest float64 `json:"longest"` // milisekundy
	Share   float64 `json:"share"`   // procent czasu jednego rdzenia
	Late    int     `json:"late"`    // ile razy przekroczył milisekundę
}

// Disk to dysk i czekanie na jego odpowiedź.
type Disk struct {
	Name    string  `json:"name"`
	Count   int64   `json:"count"`
	Longest float64 `json:"longest"`
	Average float64 `json:"average"`
	Late    int     `json:"late"`    // odpowiedzi dłuższe niż 100 ms
	Program string  `json:"program"` // kto czekał najdłużej
}

// Program to program, który czekał, na Linuksie.
type Program struct {
	Name  string  `json:"name"`
	Waits float64 `json:"waits"` // sekundy w stanie zablokowanym na dysku
}

// Stall to chwila, w której komputer naprawdę stanął: pomiar, który miał przyjść po paru milisekundach, spóźnił się dużo bardziej.
type Stall struct {
	At   time.Time `json:"at"`
	Took float64   `json:"took"` // milisekundy
	With []string  `json:"with"` // co wtedy trwało, od najdłuższego
}

type Report struct {
	At       time.Time `json:"at"`
	Seconds  float64   `json:"seconds"`
	Drivers  []Driver  `json:"drivers"`
	Disks    []Disk    `json:"disks"`
	Programs []Program `json:"programs"`
	Stalls   []Stall   `json:"stalls"`
	Lost     int64     `json:"lost"` // zdarzenia, których system nie zdążył przekazać
	Problem  string    `json:"problem"`
	Verdict  Verdict   `json:"verdict"`
}

// Verdict to wniosek. Facts są zmierzone, Guess to przypuszczenie.
type Verdict struct {
	Title string   `json:"title"`
	Facts []string `json:"facts"`
	Guess string   `json:"guess"`
	Steps []string `json:"steps"`
}

const (
	stallFrom  = 80.0 // ms, krótszych nie widać
	lateDriver = 1.0  // ms, tyle może trwać DPC według wytycznych Microsoftu z dużym zapasem
	badDriver  = 4.0
	lateDisk   = 100.0
	badDisk    = 500.0
	mostListed = 15
	mostStalls = 40
	mostWith   = 3
	mostKept   = 4096
	nearby     = 30 * time.Millisecond
)

// event to jedna długa czynność, kandydat na winnego.
type event struct {
	from, to time.Time
	name     string
}

// collector zbiera zdarzenia w trakcie nagrania.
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
			if milliseconds(length) >= stall.Took/5 { // drobiazg w tym samym czasie to jeszcze nie powód
				stall.With = append(stall.With, name)
			}
		}
		slices.SortFunc(stall.With, func(a, b string) int { return cmp.Or(cmp.Compare(shared[b], shared[a]), cmp.Compare(a, b)) })
		stall.With = stall.With[:min(len(stall.With), mostWith)]
	}
	report.Verdict = report.judge()
	return report
}
