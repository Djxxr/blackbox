package trace

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// NeedsAdmin: any account may read PSI and the state of processes.
const NeedsAdmin = false

const beat = 10 * time.Millisecond

// Run records for the given time or until `stop` is closed.
func Run(length time.Duration, stop <-chan struct{}, progress func(percent int)) (Report, error) {
	c := newCollector(time.Now())
	total := func(name string) time.Duration { return pressure(content("/proc/pressure/" + name)) }
	before := map[string]time.Duration{"io": total("io"), "memory": total("memory"), "cpu": total("cpu")}
	last, told, looked := time.Now(), -1, time.Now()
	ticker := time.NewTicker(beat)
	defer ticker.Stop()
	waiting := map[string]time.Time{}
	for running := true; running; {
		select {
		case <-stop:
			running = false
		case <-ticker.C:
		}
		now := time.Now()
		if late := now.Sub(last) - beat; milliseconds(late) >= stallFrom {
			c.stall(last, now)
		}
		last = now
		if now.Sub(looked) >= 100*time.Millisecond {
			gap := now.Sub(looked)
			looked = now
			c.blocked(waiting, now, gap)
			for _, name := range []string{"io", "memory", "cpu"} {
				if spent := total(name); spent-before[name] > gap/2 { // something stood still for more than half of this moment
					c.keep(event{now.Add(-gap), now, map[string]string{"io": "disk", "memory": "not enough RAM", "cpu": "no free CPU"}[name]})
					before[name] = spent
				} else {
					before[name] = spent
				}
			}
		}
		if percent := int(100 * now.Sub(c.began) / length); percent != told {
			told = percent
			progress(min(percent, 100))
		}
		if now.Sub(c.began) >= length {
			running = false
		}
	}
	report := c.report(time.Now())
	if _, err := os.Stat("/proc/pressure/io"); err != nil {
		report.Problem = "This kernel doesn't have PSI turned on, so only hitches and programs are visible, without the reason."
	}
	return report, nil
}

// blocked looks for processes in state D, that is those that wait for the disk and can't even be closed.
func (c *collector) blocked(waiting map[string]time.Time, now time.Time, gap time.Duration) {
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	seen := map[string]bool{}
	for _, path := range stats {
		name, state := parseStat(content(path))
		if state != "D" || name == "" || strings.HasPrefix(name, "kworker") || strings.HasPrefix(name, "jbd2") {
			continue
		}
		seen[name] = true
		c.programs[name] += gap.Seconds()
	}
	for name := range seen {
		if waiting[name].IsZero() {
			waiting[name] = now.Add(-gap)
		}
	}
	for name, since := range waiting {
		if !seen[name] {
			if milliseconds(now.Sub(since)) >= lateDisk {
				c.keep(event{since, now, "disk (waiting: " + name + ")"})
			}
			delete(waiting, name)
		}
	}
}

func parseStat(text string) (name, state string) {
	from, to := strings.IndexByte(text, '('), strings.LastIndexByte(text, ')')
	if from < 0 || to < from || len(text) < to+3 {
		return "", ""
	}
	return text[from+1 : to], text[to+2 : to+3]
}

// pressure reads "full … total=", and for the CPU "some", because there "full" is always zero.
func pressure(text string) time.Duration {
	var result time.Duration
	for line := range strings.Lines(text) {
		_, total, found := strings.Cut(strings.TrimSpace(line), "total=")
		if value, err := strconv.ParseInt(total, 10, 64); found && err == nil && value > 0 {
			result = time.Duration(value) * time.Microsecond
			if strings.HasPrefix(line, "full") {
				return result
			}
		}
	}
	return result
}

func content(path string) string {
	text, _ := os.ReadFile(path)
	return string(text)
}
