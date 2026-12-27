package box

import (
	"cmp"
	"os"
	"runtime"
	"strings"
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/events"
	"blackbox/internal/inventory"
	"blackbox/internal/record"
	"blackbox/internal/sensors"
	"blackbox/internal/slow"
)

const (
	changesOlder = 45 * 24 * time.Hour // a change from before the period could have started something too, and an older one of the same kind is an argument against
	lastMinute   = time.Minute
	longestGap   = 15 * time.Second // a longer gap between samples means that nothing was recording
)

type Diagnosis struct {
	From     int64             `json:"from"`
	To       int64             `json:"to"`
	Since    int64             `json:"since"`    // start of recordings
	Recorded int64             `json:"recorded"` // how much of this period was really recorded
	Ready    bool              `json:"ready"`    // whether the system log has been read already
	Off      bool              `json:"off"`      // the user turned off reading the log
	Blind    bool              `json:"blind"`    // it can't be read, so no crashes prove nothing
	Issues   []diagnose.Issue  `json:"issues"`
	Crashes  *diagnose.Crashes `json:"crashes,omitempty"` // comparison of minidumps, nil without a Deep scan
	// Rollbacks says, for the address of an issue, which driver can be rolled back or what happened after one was.
	Rollbacks map[string]Rollback `json:"rollbacks"`
}

// Diagnose gathers issues from the given period together with what explains them.
func (b *Box) Diagnose(from, to time.Time) (Diagnosis, error) {
	b.mutex.Lock()
	known, ready, blind := b.events, b.readOnce, b.blind
	b.mutex.Unlock()
	result := Diagnosis{From: from.UnixMilli(), To: to.UnixMilli(), Since: b.samples.First(), Ready: ready, Blind: blind, Off: !b.settings.Get().EventLog}

	evidence := diagnose.Evidence{Windows: runtime.GOOS == "windows", Before: b.before, Deep: b.Deep(), Tests: b.tests(), Now: to, Recorded: time.UnixMilli(b.samples.First())}
	if b.samples.First() == 0 {
		evidence.Recorded = time.Time{}
	}
	for _, event := range known {
		if !event.Time.Before(from) && !event.Time.After(to) {
			evidence.Events = append(evidence.Events, event)
		} else if event.Time.Before(from) {
			evidence.Earlier = append(evidence.Earlier, event)
		}
		if evidence.Known.IsZero() || event.Time.Before(evidence.Known) {
			evidence.Known = event.Time
		}
	}
	for _, mark := range b.Marks(from.Add(-changesOlder).UnixMilli(), to.UnixMilli()) {
		if mark.Kind == events.Update || mark.Kind == Changed {
			evidence.Changes = append(evidence.Changes, diagnose.Change{Time: time.UnixMilli(mark.Time), Title: mark.Title, Detail: mark.Detail})
		}
	}
	for _, one := range b.Caught() {
		if !one.At.Before(from) && !one.At.After(to) {
			evidence.Caught = append(evidence.Caught, one)
		}
	}
	if trend := b.SlowerStart(); trend != nil && trend.Times[len(trend.Times)-1] >= from.UnixMilli() {
		evidence.Starts = trend
	}
	busy, err := b.slowTime(from, to)
	evidence.Episodes, evidence.Heat, result.Recorded = busy.episodes, busy.heat, busy.recorded
	result.Issues = diagnose.Issues(evidence)
	result.Crashes = diagnose.Compare(evidence.Deep)
	result.Rollbacks = b.rollbacks(result.Issues, to)
	return result, err
}

// slowTime returns moments of load and overheating, and the total recorded time. A month is over a million samples,
// so days that have already passed are counted only once.
func (b *Box) slowTime(from, to time.Time) (busyTime, error) {
	var total busyTime
	limits := slow.For(b.settings.Get().Slow)
	first := b.samples.First()
	if first == 0 {
		return total, nil
	}
	from = later(from, time.UnixMilli(first))
	if now := time.Now(); to.After(now) {
		to = now
	}
	for start := from; start.Before(to); {
		year, month, date := start.Local().Date()
		midnight := time.Date(year, month, date+1, 0, 0, 0, 0, time.Local)
		end := midnight
		if to.Before(end) {
			end = to
		}
		key := [2]int64{start.UnixMilli(), end.UnixMilli()}
		found, cached := b.slowDays.Load(key)
		if !cached {
			finder := slow.Finder{Limits: limits}
			var heat sensors.HeatFinder
			warmth := warmth{}
			var result busyTime
			previous := int64(0)
			err := b.samples.ReadAll(key[0], key[1]-1, func(sample record.Sample) bool {
				finder.Add(sample)
				if gap := sample.Time - previous; gap < longestGap.Milliseconds() {
					result.recorded += gap
				}
				previous = sample.Time
				return true
			}, func(at int64, values []record.Value) bool {
				heat.Add(at, warmth.of(values))
				return true
			})
			if err != nil {
				return total, err
			}
			result.episodes, result.heat = finder.Episodes(), heat.Periods()
			found = result
			whole := start.Equal(time.Date(year, month, date, 0, 0, 0, 0, time.Local)) && end.Equal(midnight)
			if whole && time.Since(end) > lastMinute {
				b.slowDays.Store(key, found)
			}
		}
		day := found.(busyTime)
		total.episodes = append(total.episodes, day.episodes...)
		total.heat = append(total.heat, day.heat...)
		total.recorded += day.recorded
		start = end
	}
	return total, nil
}

// busyTime returns the moments when the computer was struggling and the total recorded time.
type busyTime struct {
	episodes []slow.Episode
	heat     []sensors.Hot
	recorded int64
}

// warmth takes only the readings that tell about overheating. It reads each name once,
// because a month is over a quarter of a million readings.
type warmth map[string]*sensors.Reading

func (w warmth) of(values []record.Value) []sensors.Reading {
	var readings []sensors.Reading
	for _, value := range values {
		known, seen := w[value.ID]
		if !seen {
			if reading, ok := sensors.Parse(value.ID); ok && (reading.Limit() > 0 || reading.Kind == sensors.Flag) {
				known = &reading
			}
			w[value.ID] = known
		}
		if known != nil {
			reading := *known
			reading.Value = float64(value.Value)
			readings = append(readings, reading)
		}
	}
	return readings
}

func parsed(values []record.Value) []sensors.Reading {
	readings := make([]sensors.Reading, 0, len(values))
	for _, value := range values {
		if reading, ok := sensors.Parse(value.ID); ok {
			reading.Value = float64(value.Value)
			readings = append(readings, reading)
		}
	}
	return readings
}

// before sums up the last measured minute of the given range.
func (b *Box) before(earliest, at time.Time) (diagnose.Reading, bool) {
	var last []record.Sample
	// The search starts just before the event and goes back further and further, because the first step is usually enough.
	for _, back := range []time.Duration{10 * time.Minute, 2 * time.Hour, 24 * time.Hour, eventsBack} {
		start := later(at.Add(-back), earliest)
		b.samples.Read(start.UnixMilli(), at.UnixMilli(), func(sample record.Sample) bool {
			for len(last) > 0 && sample.Time-last[0].Time > lastMinute.Milliseconds() {
				last = last[1:]
			}
			last = append(last, sample)
			return true
		})
		if len(last) > 0 || !start.After(earliest) {
			break
		}
	}
	if len(last) == 0 {
		return diagnose.Reading{}, false
	}
	newest := last[len(last)-1]
	reading := diagnose.Reading{Last: time.UnixMilli(newest.Time), GPU: -1, Front: newest.Front}
	gpu, gpus := 0, 0
	for _, sample := range last {
		reading.CPU += int(sample.CPU)
		reading.Mem += int(sample.Mem)
		reading.Disk += int(sample.Disk)
		reading.GPUTemp = max(reading.GPUTemp, int(sample.GPUTemp))
		reading.Lag = max(reading.Lag, int(sample.Lag))
		if sample.GPU != record.NoGPU {
			gpu += int(sample.GPU)
			gpus++
		}
	}
	for _, value := range []*int{&reading.CPU, &reading.Mem, &reading.Disk} {
		*value /= len(last)
	}
	if gpus > 0 {
		reading.GPU = gpu / gpus
	}
	b.samples.ReadAll(newest.Time-lastMinute.Milliseconds(), at.UnixMilli(), nil, func(_ int64, values []record.Value) bool {
		reading.Sensors = parsed(values) // the last reading stays
		return true
	})
	return reading, true
}

// Report prepares a description of one issue to send to someone. It sends nothing by itself.
func (b *Box) Report(id string, from, to time.Time) (string, bool, error) {
	diagnosis, err := b.Diagnose(from, to)
	if err != nil {
		return "", false, err
	}
	for _, issue := range diagnosis.Issues {
		if issue.ID == id {
			home, _ := os.UserHomeDir()
			computer, _ := os.Hostname()
			return diagnose.Report(issue, from, b.system(), home, computer), true, nil
		}
	}
	return "", false, nil
}

// system gives the name and version of the system from the snapshot.
func (b *Box) system() string {
	for _, item := range b.Inventory().Items {
		if item.Category == inventory.System && (item.Key == "windows" || item.Key == "release") {
			if version, _, _ := strings.Cut(item.Value, " "); strings.Contains(item.Name, version) {
				return item.Name // Linux usually has the version in its name already
			}
			return item.Name + " " + item.Value
		}
	}
	return cmp.Or(map[string]string{"windows": "Windows", "linux": "Linux"}[runtime.GOOS], runtime.GOOS)
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
