// Package deep reads what a standard account can't see: the state of disks, minidumps and how the system booted.
//
// It runs in a separate, short process with administrator rights, which the system asks for every time.
// The process only reads, hands the result to Blackbox and ends. Nothing with higher rights stays in the background.
package deep

import (
	"blackbox/internal/disks"
	"slices"
	"time"
)

type Source string

const (
	Smart Source = "smart"
	Dumps Source = "dumps"
	Boot  Source = "boot"
)

var Sources = []Source{Smart, Dumps, Boot}

type Report struct {
	Time     time.Time         `json:"time"`
	Read     []Source          `json:"read"`     // what was read
	Problems map[Source]string `json:"problems"` // what wasn't and why
	Disks    []Disk            `json:"disks"`
	Health   []disks.Health    `json:"health"` // the same in more detail, straight from the disks
	Dumps    []Dump            `json:"dumps"`
	Boots    []BootRun         `json:"boots"` // from the newest
}

// Disk is SMART data. A nil pointer means that the disk doesn't give this value, which isn't the same as zero.
type Disk struct {
	Name        string `json:"name"`
	Media       string `json:"media"`
	Healthy     bool   `json:"healthy"`
	Status      string `json:"status"`
	Wear        *int64 `json:"wear"` // percent of wear, 0 is new
	Temperature *int64 `json:"temperature"`
	Hours       *int64 `json:"hours"`
	Errors      *int64 `json:"errors"` // errors the disk didn't repair
}

const wornOut = 90 // the percentage from which manufacturers tell you to think about replacing

// Worrying says that the disk itself reports trouble.
func (d Disk) Worrying() bool {
	return !d.Healthy || d.Wear != nil && *d.Wear >= wornOut || d.Errors != nil && *d.Errors > 0
}

// BootRun is one start of the system.
type BootRun struct {
	Time    time.Time `json:"time"`
	Total   int64     `json:"total"`   // milliseconds until the computer had nothing more to do
	Desktop int64     `json:"desktop"` // of them until the desktop appeared, 0 when unknown
	Update  bool      `json:"update"`  // the start after installing an update
	Slow    []Slow    `json:"slow"`    // what made this start longer
}

type Slow struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Took int64  `json:"took"`
}

// Collect reads the chosen sources. Trouble with one doesn't stop the others.
func Collect(sources []Source) Report {
	report := Report{Time: time.Now(), Read: []Source{}, Problems: map[Source]string{}, Disks: []Disk{}, Dumps: []Dump{}, Boots: []BootRun{}}
	readers := map[Source]func(*Report) error{Smart: readDisks, Dumps: readDumps, Boot: readBoots}
	for _, source := range Sources {
		if !slices.Contains(sources, source) {
			continue
		}
		if err := readers[source](&report); err != nil {
			report.Problems[source] = err.Error()
		} else {
			report.Read = append(report.Read, source)
		}
	}
	return report
}

// Keep carries over from the previous reading the sources nobody asked for this time.
func (r *Report) Keep(before Report) {
	asked := func(source Source) bool {
		_, failed := r.Problems[source]
		return failed || slices.Contains(r.Read, source)
	}
	for _, source := range before.Read {
		if asked(source) {
			continue
		}
		r.Read = append(r.Read, source)
		switch source {
		case Smart:
			r.Disks, r.Health = before.Disks, before.Health
		case Dumps:
			r.Dumps = before.Dumps
		case Boot:
			r.Boots = before.Boots
		}
	}
}
