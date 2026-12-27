package trace

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Watching keeps only the last seconds in memory, like a flight recorder, and writes a moment down when something really stops.

const (
	watchStall = 250.0            // ms in which even the most urgent thread got no time
	watchDisk  = 1500.0           // ms without an answer from a disk
	asleep     = 30 * time.Second // a longer break is sleep or a paused virtual machine, not a freeze
	settle     = 2500 * time.Millisecond
	remember   = 20 * time.Second
	restAfter  = 30 * time.Second // a series of stalls is one freeze
	mostRecent = 2048
)

type Kind string

const (
	Freeze Kind = "freeze" // the whole computer stood still
	Wait   Kind = "disk"   // programs waited for a disk, the rest worked
)

// Caught is one freeze that was noticed by itself.
type Caught struct {
	At   time.Time `json:"at"`
	Took float64   `json:"took"` // milliseconds
	Kind Kind      `json:"kind"`
	With []string  `json:"with"` // what was going on then, from the longest
}

// watcher remembers the last long actions and waits for a stall to compare them with.
type watcher struct {
	mutex   sync.Mutex
	recent  []event
	pending []Caught
	quiet   time.Time // nothing new is written down before this
	keep    func(Caught)
}

func (w *watcher) add(one event) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if len(w.recent) == mostRecent {
		w.recent = slices.Delete(w.recent, 0, mostRecent/2)
	}
	w.recent = append(w.recent, one)
}

func (w *watcher) driver(name string, end time.Time, length time.Duration) {
	if milliseconds(length) >= lateDriver {
		w.add(event{end.Add(-length), end, "driver " + name})
	}
}

func (w *watcher) disk(name, program string, end time.Time, length time.Duration) {
	took := milliseconds(length)
	if took < lateDisk {
		return
	}
	w.add(event{end.Add(-length), end, waited(name, program)})
	if took >= watchDisk && length < asleep {
		w.stall(Caught{At: end.Add(-length), Took: took, Kind: Wait})
	}
}

func waited(disk, program string) string {
	if program == "" {
		return "disk " + disk
	}
	return "disk " + disk + " (waiting: " + program + ")"
}

func (w *watcher) stall(one Caught) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	w.pending = append(w.pending, one)
}

// tick writes down a stall once everything that happened around it has arrived, and forgets what is too old.
func (w *watcher) tick(now time.Time) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if len(w.pending) > 0 {
		last := w.pending[len(w.pending)-1]
		if now.Sub(last.end()) < settle {
			return
		}
		// The whole computer standing still matters more than a disk alone, then the longest one.
		worst := slices.MinFunc(w.pending, func(a, b Caught) int {
			return cmp.Or(cmp.Compare(b.weight(), a.weight()), cmp.Compare(b.Took, a.Took))
		})
		w.pending = nil
		if !worst.At.Before(w.quiet) {
			worst.With = during(w.recent, worst.At, worst.end(), worst.Took)
			w.quiet = worst.end().Add(restAfter)
			w.keep(worst)
		}
	}
	w.recent = slices.DeleteFunc(w.recent, func(one event) bool { return now.Sub(one.to) > remember })
}

func (c Caught) weight() int {
	if c.Kind == Freeze {
		return 1
	}
	return 0
}

func (c Caught) end() time.Time { return c.At.Add(time.Duration(c.Took * float64(time.Millisecond))) }

// during says what took a noticeable part of the given moment, from the longest.
func during(long []event, start, end time.Time, took float64) []string {
	shared := map[string]time.Duration{}
	for _, one := range long {
		from, to := one.from, one.to
		if from.Before(start.Add(-nearby)) {
			from = start.Add(-nearby)
		}
		if to.After(end.Add(nearby)) {
			to = end.Add(nearby)
		}
		if to.After(from) {
			shared[one.name] += to.Sub(from)
		}
	}
	with := []string{}
	for name, length := range shared {
		if milliseconds(length) >= took/5 { // a trifle at the same time isn't a reason yet
			with = append(with, name)
		}
	}
	slices.SortFunc(with, func(a, b string) int { return cmp.Or(cmp.Compare(shared[b], shared[a]), cmp.Compare(a, b)) })
	return with[:min(len(with), mostWith)]
}

// Title says what happened in one sentence.
func (c Caught) Title() string {
	took := number(c.Took/1000) + " s"
	if c.Kind == Wait {
		if len(c.With) > 0 {
			name, _, _ := strings.Cut(c.With[0], " (waiting: ")
			if name = strings.TrimSpace(strings.TrimPrefix(name, "disk")); name != "" {
				return fmt.Sprintf("%s didn't respond for %s", name, took)
			}
		}
		return fmt.Sprintf("The disk didn't respond for %s", took)
	}
	return fmt.Sprintf("The computer froze for %s", took)
}

// Blames names the driver or disk that was working during the freeze, and says what it is and what to do.
func (c Caught) Blames() (name, what, step string) {
	if len(c.With) == 0 {
		return "", "", ""
	}
	if driver, ok := strings.CutPrefix(c.With[0], "driver "); ok {
		found := about(driver)
		return driver, found.what, found.step
	}
	return c.With[0], "", "See the health of this disk in Hardware, Disks."
}

var (
	errExpensive  = errors.New("watching for freezes took too much of the processor here, so it turned itself off. You can still record by hand")
	errNoPressure = errors.New("this kernel doesn't have PSI turned on, so freezes can't be explained")
)
