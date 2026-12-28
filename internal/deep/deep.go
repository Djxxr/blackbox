// Package deep reads what a standard account can't see: the state of disks, minidumps and how the system booted.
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
	Read     []Source          `json:"read"`
	Problems map[Source]string `json:"problems"`
	Disks    []Disk            `json:"disks"`
	Health   []disks.Health    `json:"health"`
	Dumps    []Dump            `json:"dumps"`
	Boots    []BootRun         `json:"boots"`
}

type Disk struct {
	Name        string `json:"name"`
	Media       string `json:"media"`
	Healthy     bool   `json:"healthy"`
	Status      string `json:"status"`
	Wear        *int64 `json:"wear"` // percent of wear, 0 is new
	Temperature *int64 `json:"temperature"`
	Hours       *int64 `json:"hours"`
	Errors      *int64 `json:"errors"`
}

const wornOut = 90

func (d Disk) Worrying() bool {
	return !d.Healthy || d.Wear != nil && *d.Wear >= wornOut || d.Errors != nil && *d.Errors > 0
}

type BootRun struct {
	Time    time.Time `json:"time"`
	Total   int64     `json:"total"`
	Desktop int64     `json:"desktop"`
	Update  bool      `json:"update"`
	Slow    []Slow    `json:"slow"`
}

type Slow struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Took int64  `json:"took"`
}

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
