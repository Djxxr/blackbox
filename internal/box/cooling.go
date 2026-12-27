package box

import (
	"time"

	"blackbox/internal/cooling"
	"blackbox/internal/record"
	"blackbox/internal/sensors"
)

const samplesKept = 2 * time.Minute

// Temperatures returns recorded temperatures from the given time. They stay in memory for a while, because while a curve is being drawn
// the window asks for them after every change.
func (b *Box) Temperatures(from, to int64) ([]cooling.Sample, error) {
	b.coolMutex.Lock()
	defer b.coolMutex.Unlock()
	if time.Since(b.coolRead) < samplesKept {
		return b.coolSamples, nil
	}
	known := map[string]sensors.Reading{}
	samples := []cooling.Sample{}
	err := b.samples.ReadAll(from, to, nil, func(at int64, values []record.Value) bool {
		readings := make([]sensors.Reading, 0, 8)
		for _, value := range values {
			reading, seen := known[value.ID]
			if !seen {
				reading, _ = sensors.Parse(value.ID)
				known[value.ID] = reading
			}
			if reading.Kind == sensors.Temperature {
				reading.Value = float64(value.Value)
				readings = append(readings, reading)
			}
		}
		samples = append(samples, cooling.Sample{At: time.UnixMilli(at), Temperatures: cooling.Temperatures(readings)})
		return true
	})
	if err == nil {
		b.coolSamples, b.coolRead = samples, time.Now()
		time.AfterFunc(samplesKept, func() { // a week of recordings has no business in memory when nobody is looking at it
			b.coolMutex.Lock()
			defer b.coolMutex.Unlock()
			if time.Since(b.coolRead) >= samplesKept {
				b.coolSamples = nil
			}
		})
	}
	return samples, err
}
