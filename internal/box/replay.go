package box

import (
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/events"
	"blackbox/internal/record"
	"blackbox/internal/sensors"
)

const (
	replayAfter = 10 * time.Second // what the computer did right after a program crashed
	replayLong  = 2 * time.Minute  // a freeze or overload is shown whole, unless it is longer than this
)

// Replay is what was recorded around an event, sample by sample.
type Replay struct {
	At      int64   `json:"at"`   // when it happened; after a sudden power-off, the last sample, because the system only knows about it from the next start
	From    int64   `json:"from"` // beginning and end of what there is to play
	To      int64   `json:"to"`
	Stopped bool    `json:"stopped"` // the recording broke off with the last sample
	Steps   []Step  `json:"steps"`
	Senses  []Sense `json:"senses"`
}

// Step is one sample.
type Step struct {
	Time    int64         `json:"time"`
	CPU     int           `json:"cpu"`
	Mem     int           `json:"mem"`
	Disk    int           `json:"disk"`
	GPU     int           `json:"gpu"` // -1 when it couldn't be measured
	GPUTemp int           `json:"gpuTemp"`
	Front   string        `json:"front"`
	Procs   []record.Proc `json:"procs"`
}

// Sense is what all sensors showed at one moment.
type Sense struct {
	Time     int64             `json:"time"`
	Readings []sensors.Reading `json:"readings"`
}

// Replay returns the samples from before the event that began at `from` and ended at `to`.
func (b *Box) Replay(from, to int64, length time.Duration) (Replay, error) {
	replay := Replay{At: from, Steps: []Step{}, Senses: []Sense{}}
	b.mutex.Lock()
	known := b.events
	b.mutex.Unlock()
	start, end := from-length.Milliseconds(), max(min(to, from+replayLong.Milliseconds()), from+replayAfter.Milliseconds())
	for _, event := range known {
		if event.Time.UnixMilli() != from || event.Type != events.PowerLoss && event.Type != events.BlueScreen {
			continue
		}
		earliest, at := diagnose.Window(known, event)
		reading, found := b.before(earliest, at)
		if !found {
			return replay, nil
		}
		end = reading.Last.UnixMilli()
		start = max(end-length.Milliseconds(), earliest.UnixMilli())
		from, replay.At, replay.Stopped = end, end, true // the system itself says that the power went out
		break
	}
	err := b.samples.ReadAll(start, end, func(sample record.Sample) bool {
		step := Step{Time: sample.Time, CPU: int(sample.CPU), Mem: int(sample.Mem), Disk: int(sample.Disk), GPU: -1,
			GPUTemp: int(sample.GPUTemp), Front: sample.Front, Procs: append([]record.Proc{}, sample.Procs...)}
		if sample.GPU != record.NoGPU {
			step.GPU = int(sample.GPU)
		}
		// Before a break in the recording the computer was off or asleep, and that isn't the minute that matters.
		if n := len(replay.Steps); n > 0 && sample.Time-replay.Steps[n-1].Time > longestGap.Milliseconds() && replay.Steps[n-1].Time < from-longestGap.Milliseconds() {
			replay.Steps = replay.Steps[:0]
		}
		replay.Steps = append(replay.Steps, step)
		return true
	}, func(at int64, values []record.Value) bool {
		replay.Senses = append(replay.Senses, Sense{at, parsed(values)})
		return true
	})
	if err != nil || len(replay.Steps) == 0 {
		return replay, err
	}
	replay.From, replay.To = replay.Steps[0].Time, replay.Steps[len(replay.Steps)-1].Time
	if replay.To < from-longestGap.Milliseconds() && end > replay.To {
		replay.Steps, replay.Senses = []Step{}, []Sense{} // it ended long before the event, so it says nothing about it
		return replay, nil
	}
	if replay.Stopped {
		return replay, nil
	}
	replay.Stopped = replay.To < time.Now().Add(-longestGap).UnixMilli()
	err = b.samples.Read(replay.To+1, replay.To+longestGap.Milliseconds(), func(record.Sample) bool {
		replay.Stopped = false
		return false
	})
	return replay, err
}
