package box

import (
	"runtime"
	"slices"
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/meter"
	"blackbox/internal/record"
	"blackbox/internal/slow"
)

const (
	slowdownBack  = 2 * time.Minute
	usualBack     = 7 * 24 * time.Hour
	usualLife     = 15 * time.Minute // a week's average doesn't change from minute to minute
	enoughUsual   = 900              // samples, that is about half an hour
	mostSlowTimes = 60
)

// Slowdown checks the last 2 minutes.
func (b *Box) Slowdown() (diagnose.Slowdown, error) {
	now := time.Now()
	from, to := now.Add(-slowdownBack).UnixMilli(), now.UnixMilli()
	moment, err := b.Moment(from, to)
	if err != nil {
		return diagnose.Slowdown{}, err
	}
	load := diagnose.Load{
		Samples: moment.Samples, CPU: moment.CPU, Mem: moment.Mem, Disk: moment.Disk, GPU: moment.GPU, Front: moment.Front, Procs: moment.Procs,
	}
	limit := slow.For(b.settings.Get().Slow).Lag
	err = b.samples.Read(from, to, func(sample record.Sample) bool {
		load.Lag = max(load.Lag, int(sample.Lag))
		if int64(sample.Lag) >= limit {
			load.Late++
		}
		return true
	})
	if err != nil {
		return diagnose.Slowdown{}, err
	}
	usual, err := b.usual(now)
	if err != nil {
		return diagnose.Slowdown{}, err
	}
	free := 1.0
	if volumes := meter.Volumes(); len(volumes) > 0 {
		free = float64(volumes[0].Free) / float64(volumes[0].Total)
	}
	readings, _, _ := b.Sensors()
	return load.Explain(usual, readings, free, runtime.NumCPU()), nil
}

// usual counts how much programs and the whole computer normally take.
func (b *Box) usual(now time.Time) (diagnose.Usual, error) {
	b.usualMutex.Lock()
	defer b.usualMutex.Unlock()
	if now.Sub(b.usualAt) < usualLife {
		return b.usually, nil
	}
	from, to := now.Add(-usualBack).UnixMilli(), now.Add(-slowdownBack).UnixMilli()
	usage, err := b.Load(from, to)
	if err != nil {
		return diagnose.Usual{}, err
	}
	usual := diagnose.Usual{Procs: map[string]record.Proc{}}
	for _, used := range usage {
		usual.Procs[used.Name] = record.Proc{Name: used.Name, CPU: uint16(used.CPU), Mem: uint32(used.Mem), Disk: uint32(used.Disk)}
	}
	moment, err := b.Moment(from, to)
	usual.Known = moment.Samples >= enoughUsual
	usual.CPU, usual.Mem, usual.Disk = moment.CPU, moment.Mem, moment.Disk
	b.usually, b.usualAt = usual, now
	return usual, err
}

// SlowTimes returns the moments when the computer couldn't keep up, from the newest.
func (b *Box) SlowTimes(from, to time.Time) ([]slow.Episode, error) {
	found, err := b.slowTime(from, to)
	episodes := slices.Clone(found.episodes)
	slices.Reverse(episodes)
	return append([]slow.Episode{}, episodes[:min(len(episodes), mostSlowTimes)]...), err
}
