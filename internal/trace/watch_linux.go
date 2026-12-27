package trace

import (
	"os"
	"time"
)

const (
	watchBeat  = 20 * time.Millisecond
	watchLook  = 500 * time.Millisecond
	watchEvery = time.Second
)

// Watch listens until `stop` is closed. On Linux the kernel itself measures waiting (PSI), so a standard account is enough.
// The list of processes is read only when something is already waiting for a disk, because reading it all the time would cost too much.
func Watch(stop <-chan struct{}, keep func(Caught)) error {
	if _, err := os.Stat("/proc/pressure/io"); err != nil {
		return errNoPressure
	}
	w := &watcher{keep: keep}
	total := func(name string) time.Duration { return pressure(content("/proc/pressure/" + name)) }
	names := map[string]string{"io": "disk", "memory": "not enough RAM", "cpu": "no free CPU"}
	before := map[string]time.Duration{}
	for name := range names {
		before[name] = total(name)
	}
	ticker := time.NewTicker(watchBeat)
	defer ticker.Stop()
	last := time.Now()
	looked, ticked := last, last
	waiting := map[string]time.Time{}
	waits := newCollector(last)
	for {
		select {
		case <-stop:
			return nil
		case <-ticker.C:
		}
		now := time.Now()
		if gap := now.Sub(last); milliseconds(gap-watchBeat) >= watchStall && gap < asleep { // this clock stands still during sleep
			w.stall(Caught{At: last, Took: milliseconds(gap), Kind: Freeze})
		}
		last = now
		if gap := now.Sub(looked); gap >= watchLook {
			looked = now
			busy := false
			for name, what := range names {
				spent := total(name)
				if spent-before[name] > gap/2 { // something stood still for more than half of this moment
					w.add(event{now.Add(-gap), now, what})
					busy = busy || name == "io"
				}
				before[name] = spent
			}
			if busy || len(waiting) > 0 {
				waits.long = nil
				waits.blocked(waiting, now, gap)
				for _, one := range waits.long { // a program that has just stopped waiting
					w.add(one)
					if took := one.to.Sub(one.from); milliseconds(took) >= watchDisk && took < asleep {
						w.stall(Caught{At: one.from, Took: milliseconds(took), Kind: Wait})
					}
				}
			}
		}
		if now.Sub(ticked) >= watchEvery {
			ticked = now
			w.tick(now)
		}
	}
}
