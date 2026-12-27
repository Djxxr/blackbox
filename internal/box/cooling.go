package box

import (
	"time"

	"blackbox/internal/cooling"
	"blackbox/internal/record"
	"blackbox/internal/sensors"
)

const samplesKept = 2 * time.Minute

// Temperatures zwraca nagrane temperatury z podanego czasu. Przez chwilę zostają w pamięci, bo przy rysowaniu krzywej
// okno pyta o nie po każdej zmianie.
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
		time.AfterFunc(samplesKept, func() { // tydzień nagrań nie ma czego szukać w pamięci, gdy nikt na niego nie patrzy
			b.coolMutex.Lock()
			defer b.coolMutex.Unlock()
			if time.Since(b.coolRead) >= samplesKept {
				b.coolSamples = nil
			}
		})
	}
	return samples, err
}
