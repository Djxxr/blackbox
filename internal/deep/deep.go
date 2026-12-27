// Package deep czyta to, czego zwykłe konto nie widzi: stan dysków, minidumpy i przebieg startu systemu.
//
// Działa w osobnym, krótkim procesie z uprawnieniami administratora, o które za każdym razem pyta system.
// Proces tylko czyta, oddaje wynik Blackboxowi i się kończy. Nic nie zostaje w tle z większymi prawami.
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
	Read     []Source          `json:"read"`     // co udało się odczytać
	Problems map[Source]string `json:"problems"` // czego nie i dlaczego
	Disks    []Disk            `json:"disks"`
	Health   []disks.Health    `json:"health"` // to samo dokładniej, prosto z dysków
	Dumps    []Dump            `json:"dumps"`
	Boots    []BootRun         `json:"boots"` // od najnowszego
}

// Disk to dane SMART. Wskaźnik nil znaczy, że dysk tej wartości nie podaje, a to nie to samo co zero.
type Disk struct {
	Name        string `json:"name"`
	Media       string `json:"media"`
	Healthy     bool   `json:"healthy"`
	Status      string `json:"status"`
	Wear        *int64 `json:"wear"` // procent zużycia, 0 to nowy
	Temperature *int64 `json:"temperature"`
	Hours       *int64 `json:"hours"`
	Errors      *int64 `json:"errors"` // błędy, których dysk nie naprawił
}

const wornOut = 90 // procent, od którego producenci każą myśleć o wymianie

// Worrying mówi, że dysk sam zgłasza kłopot.
func (d Disk) Worrying() bool {
	return !d.Healthy || d.Wear != nil && *d.Wear >= wornOut || d.Errors != nil && *d.Errors > 0
}

// BootRun to jeden start systemu.
type BootRun struct {
	Time  time.Time `json:"time"`
	Total int64     `json:"total"` // milisekundy do gotowego pulpitu
	Slow  []Slow    `json:"slow"`  // co ten start wydłużyło
}

type Slow struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Took int64  `json:"took"`
}

// Collect czyta wybrane źródła. Kłopot z jednym nie zatrzymuje pozostałych.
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

// Keep przenosi z poprzedniego odczytu źródła, o które tym razem nikt nie pytał.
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
