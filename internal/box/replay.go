package box

import (
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/events"
	"blackbox/internal/record"
	"blackbox/internal/sensors"
)

const (
	replayAfter = 10 * time.Second
	replayLong  = 2 * time.Minute
)

type Replay struct {
	At      int64   `json:"at"`
	From    int64   `json:"from"`
	To      int64   `json:"to"`
	Stopped bool    `json:"stopped"`
	Steps   []Step  `json:"steps"`
	Senses  []Sense `json:"senses"`
}

type Step struct {
	Time    int64         `json:"time"`
	CPU     int           `json:"cpu"`
	Mem     int           `json:"mem"`
	Disk    int           `json:"disk"`
	GPU     int           `json:"gpu"`
	GPUTemp int           `json:"gpuTemp"`
	Front   string        `json:"front"`
	Procs   []record.Proc `json:"procs"`
}

type Sense struct {
	Time     int64             `json:"time"`
	Readings []sensors.Reading `json:"readings"`
}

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
		from, replay.At, replay.Stopped = end, end, true
		break
	}
	err := b.samples.ReadAll(start, end, func(sample record.Sample) bool {
		step := Step{Time: sample.Time, CPU: int(sample.CPU), Mem: int(sample.Mem), Disk: int(sample.Disk), GPU: -1,
			GPUTemp: int(sample.GPUTemp), Front: sample.Front, Procs: append([]record.Proc{}, sample.Procs...)}
		if sample.GPU != record.NoGPU {
			step.GPU = int(sample.GPU)
		}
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
		replay.Steps, replay.Senses = []Step{}, []Sense{}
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
