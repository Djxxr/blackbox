// Package boots measures how long the computer takes to start and notices when it begins to take longer.
package boots

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/record"
)

type Kind string

const (
	Full  Kind = "full"
	Fast  Kind = "fast"
	Other Kind = "other"
)

type Start struct {
	At     int64 `json:"at"` // milliseconds since 1970
	Kind   Kind  `json:"kind"`
	SignIn int64 `json:"signIn"` // 0 when unknown
}

type Busy struct {
	Name string `json:"name"`
	CPU  int64  `json:"cpu"`  // milliseconds of the whole processor
	Disk int64  `json:"disk"` // MB
}

type Boot struct {
	Start
	Settled int64       `json:"settled"`
	Busy    []Busy      `json:"busy"`
	Total   int64       `json:"total"`
	Desktop int64       `json:"desktop"`
	Slow    []deep.Slow `json:"slow"`
	Update  bool        `json:"update"`
}

const (
	quietFor   = 10 * time.Second
	quietCPU   = 250 // per mille
	quietDisk  = 400
	givesUp    = 5 * time.Minute
	late       = time.Minute
	hole       = 15 * time.Second
	sameStart  = 6 * time.Minute
	worthCPU   = 300
	worthDisk  = 50
	mostBusy   = 8
	keepFor    = 400 * 24 * time.Hour
	mostKept   = 1500
	Conclusive = givesUp + hole
)

func Settle(signIn int64, samples []record.Sample) (settled int64, busy []Busy) {
	if signIn == 0 || len(samples) == 0 || samples[0].Time-signIn > late.Milliseconds() {
		return 0, nil
	}
	used := map[string]*Busy{}
	quiet, previous := int64(0), samples[0].Time
	for _, sample := range samples {
		if sample.Time-previous > hole.Milliseconds() || sample.Time-signIn > givesUp.Milliseconds() {
			return 0, nil
		}
		passed := sample.Time - previous
		previous = sample.Time
		if sample.CPU > quietCPU || sample.Disk > quietDisk {
			quiet = 0
		} else if quiet == 0 {
			quiet = sample.Time
		}
		if quiet > 0 && sample.Time-quiet >= quietFor.Milliseconds() {
			return max(quiet-signIn, 1), most(used)
		}
		for _, program := range sample.Procs {
			one := used[program.Name]
			if one == nil {
				one = &Busy{Name: program.Name}
				used[program.Name] = one
			}
			one.CPU += int64(program.CPU) * passed / 1000
			one.Disk += int64(program.Disk) * passed / 1000 // KB until the end
		}
	}
	return 0, nil
}

func most(used map[string]*Busy) []Busy {
	list := []Busy{}
	for _, one := range used {
		if one.Disk /= 1024; one.CPU >= worthCPU || one.Disk >= worthDisk {
			list = append(list, *one)
		}
	}
	slices.SortFunc(list, func(a, b Busy) int {
		return cmp.Or(cmp.Compare(b.CPU+10*b.Disk, a.CPU+10*a.Disk), cmp.Compare(a.Name, b.Name))
	})
	return list[:min(len(list), mostBusy)]
}

func Add(known []Boot, fresh ...Boot) ([]Boot, bool) {
	list, changed := slices.Clone(known), false
	for _, one := range fresh {
		if one.At == 0 {
			continue
		}
		i := slices.IndexFunc(list, func(old Boot) bool {
			return time.Duration(max(old.At-one.At, one.At-old.At))*time.Millisecond < sameStart
		})
		if i < 0 {
			list, changed = append(list, one), true
			continue
		}
		old := &list[i]
		if old.Settled == 0 && one.Settled > 0 {
			old.Settled, old.Busy, changed = one.Settled, one.Busy, true
		}
		if old.SignIn == 0 && one.SignIn > 0 {
			old.SignIn, changed = one.SignIn, true
		}
		if old.Total == 0 && one.Total > 0 {
			old.Total, old.Desktop, old.Slow, old.Update, changed = one.Total, one.Desktop, one.Slow, one.Update, true
		}
		if old.Kind == Other && one.Kind != Other {
			old.Kind, changed = one.Kind, true
		}
		if old.Kind == Other && old.SignIn > 0 && old.Total > 0 {
			old.Kind = Fast
		}
	}
	slices.SortFunc(list, func(a, b Boot) int { return cmp.Compare(a.At, b.At) })
	limit := time.Now().Add(-keepFor).UnixMilli()
	list = slices.DeleteFunc(list, func(one Boot) bool { return one.At < limit })
	return list[max(0, len(list)-mostKept):], changed
}

func From(runs []deep.BootRun) []Boot {
	list := []Boot{}
	for _, run := range runs {
		list = append(list, Boot{Start: Start{At: run.Time.UnixMilli(), Kind: Other}, Total: run.Total, Desktop: run.Desktop, Slow: run.Slow, Update: run.Update})
	}
	return list
}

type Metric string

const (
	Whole Metric = "total"
	After Metric = "settled"
)

func (b Boot) value(metric Metric) int64 {
	if metric == Whole {
		return b.Total
	}
	return b.Settled
}

type Grown struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Before int64  `json:"before"` // milliseconds, a usual value
	After  int64  `json:"after"`
	Disk   int64  `json:"disk"`
	New    bool   `json:"new"`
}

type Trend struct {
	Metric Metric  `json:"metric"`
	Kind   Kind    `json:"kind"`
	Since  int64   `json:"since"`
	Before int64   `json:"before"`
	After  int64   `json:"after"`
	Counts [2]int  `json:"counts"`
	Times  []int64 `json:"times"`
	Known  int64   `json:"known"`
	Grown  []Grown `json:"grown"`
}

const (
	lookBack     = 60 * 24 * time.Hour
	enoughBefore = 4
	enoughAfter  = 4
	plenty       = 7
	worthMore    = 5_000 // milliseconds
	worthShare   = 0.25
	worthPart    = 1_000
	worthParts   = 0.15
	mostGrown    = 4
)

func Slower(boots []Boot, now time.Time) *Trend {
	var found *Trend
	for _, metric := range []Metric{Whole, After} {
		for _, kind := range []Kind{Full, Fast, Other} { // Fast Startup is faster by nature, so each kind is compared with itself
			if metric == Whole && kind == Other {
				continue
			}
			var list []Boot
			for _, one := range boots {
				if one.Kind == kind && !one.Update && one.value(metric) > 0 && one.At > now.Add(-lookBack).UnixMilli() {
					list = append(list, one)
				}
			}
			if trend := step(list, metric); trend != nil && (found == nil || trend.After-trend.Before > found.After-found.Before) {
				trend.Kind, found = kind, trend
			}
		}
		if found != nil {
			break
		}
	}
	return found
}

func step(list []Boot, metric Metric) *Trend {
	values := make([]int64, len(list))
	for i, one := range list {
		values[i] = one.value(metric)
	}
	if len(values) < enoughBefore+enoughAfter {
		return nil
	}
	limit := (quantile(values, 0.9) - quantile(values, 0.1)) / 2
	best, split := int64(0), -1
	for i := enoughBefore; i+enoughAfter <= len(values); i++ {
		if off := misfit(values[:i], limit) + misfit(values[i:], limit); split < 0 || off <= best {
			best, split = off, i
		}
	}
	before, after := values[:split], values[split:]
	usual, now := seconds(quantile(before, 0.5)), seconds(quantile(after, 0.5))
	least := quantile(after, 0.25)
	if len(after) < plenty {
		least = slices.Min(after)
	}
	recent := quantile(after[len(after)-enoughAfter:], 0.5)
	more := now - usual
	switch {
	case more < worthMore || float64(more) < worthShare*float64(usual),
		least <= quantile(before, 0.75),
		recent < usual+more/2:
		return nil
	}
	trend := &Trend{Metric: metric, Since: list[split].At, Before: usual, After: now, Counts: [2]int{split, len(list) - split}, Known: list[0].At}
	for _, one := range list[split:] {
		trend.Times = append(trend.Times, one.At)
	}
	trend.Grown = grown(list[:split], list[split:], metric, more)
	return trend
}

func misfit(values []int64, limit int64) (sum int64) {
	middle := quantile(values, 0.5)
	for _, value := range values {
		sum += min(max(value-middle, middle-value), limit)
	}
	return sum
}

func seconds(value int64) int64 { return (value + 500) / 1000 * 1000 }

func quantile(values []int64, share float64) int64 {
	sorted := slices.Sorted(slices.Values(values))
	at := share * float64(len(sorted)-1)
	low := int(at)
	if low+1 >= len(sorted) {
		return sorted[low]
	}
	return sorted[low] + int64((at-float64(low))*float64(sorted[low+1]-sorted[low]))
}

type part struct{ kind, name string }

func grown(before, after []Boot, metric Metric, more int64) []Grown {
	names, took, disk := map[part]string{}, map[part][2][]int64{}, map[part][2][]int64{}
	for side, list := range [2][]Boot{before, after} {
		for i, one := range list {
			note := func(kind, name string, time, size int64) {
				key := part{kind, strings.ToLower(name)}
				names[key] = name
				for into, value := range map[*map[part][2][]int64]int64{&took: time, &disk: size} {
					sides := (*into)[key]
					for len(sides[side]) < i {
						sides[side] = append(sides[side], 0)
					}
					if len(sides[side]) == i {
						sides[side] = append(sides[side], value)
					} else {
						sides[side][i] += value
					}
					(*into)[key] = sides
				}
			}
			if metric == Whole {
				for _, slow := range one.Slow {
					note(slow.Kind, slow.Name, slow.Took, 0)
				}
			} else {
				for _, busy := range one.Busy {
					note("busy", busy.Name, busy.CPU, busy.Disk)
				}
			}
		}
	}
	middle := func(values []int64, count int) int64 {
		full := make([]int64, count)
		copy(full, values)
		return quantile(full, 0.5)
	}
	list := []Grown{}
	for key, sides := range took {
		one := Grown{Name: names[key], Kind: key.kind, Before: middle(sides[0], len(before)), After: middle(sides[1], len(after)), New: len(sides[0]) == 0}
		one.Disk = middle(disk[key][1], len(after)) - middle(disk[key][0], len(before))
		if rise := one.After - one.Before; rise >= max(worthPart, int64(worthParts*float64(more))) || key.kind == "busy" && one.Disk >= 500 {
			list = append(list, one)
		}
	}
	weight := func(one Grown) int64 { return one.After - one.Before + 10*max(one.Disk, 0) }
	slices.SortFunc(list, func(a, b Grown) int {
		return cmp.Or(cmp.Compare(weight(b), weight(a)), cmp.Compare(a.Name, b.Name))
	})
	return list[:min(len(list), mostGrown)]
}
