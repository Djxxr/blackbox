package box

import (
	"cmp"
	"log"
	"slices"
	"time"

	"blackbox/internal/record"
	"blackbox/internal/sensors"
)

const (
	sensorsEvery = 10 * time.Second
	sensorsEco   = 30 * time.Second
	sensorsHurry = 2 * time.Second
	stale        = 90 * time.Second // starszy odczyt nie opisuje już teraźniejszości
	hotInRow     = 6                // tyle gorących odczytów z rzędu warto zgłosić
	heatSilence  = 3 * time.Hour
	lineBuckets  = 120
)

// sense nagrywa czujniki. Robi to rzadziej niż pomiary, bo temperatura i napięcie zmieniają się wolniej.
func (b *Box) sense(stop <-chan struct{}) {
	reader := sensors.New()
	failed := ""
	inRow := 0
	var warned time.Time
	for {
		choices := b.settings.Get()
		every := sensorsEvery
		if choices.Interval > 2 {
			every = sensorsEco
		}
		if b.hurry.Load() {
			every = sensorsHurry
		}
		if choices.Sensors {
			readings, source := reader.Read(choices.Outside)
			now := time.Now()
			values := make([]record.Value, len(readings))
			for i, reading := range readings {
				values[i] = record.Value{ID: reading.ID(), Value: float32(reading.Value)}
			}
			var err error
			if len(values) > 0 {
				err = b.samples.AppendSensors(now.UnixMilli(), values)
			}
			if message := text(err); message != failed {
				failed = message
				log.Printf("Sensors: %v", err)
			}
			b.mutex.Lock()
			b.sensors, b.sensorSource, b.sensedAt = readings, source, now
			b.mutex.Unlock()

			hottest, known := sensors.Hottest(readings, sensors.CPU)
			if known && hottest.Value >= hottest.Limit() {
				inRow++
			} else {
				inRow = 0
			}
			if inRow >= hotInRow && now.Sub(warned) > heatSilence {
				warned = now
				b.tell(Alert{Serious: true, Title: "The CPU is at its temperature limit", Text: "Check the fans and dust. Click to see the sensors.", Place: "hardware/sensors"})
			}
		} else {
			b.mutex.Lock()
			b.sensors, b.sensorSource = nil, sensors.None
			b.mutex.Unlock()
		}
		select {
		case <-stop:
			return
		case <-b.wake: // użytkownik zmienił ustawienia albo chce sprawdzić jeszcze raz
			reader.Wake()
		case <-time.After(every):
		}
	}
}

// Wake każe odczytać czujniki od razu.
func (b *Box) Wake() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// Sensors zwraca ostatnie odczyty, o ile są świeże.
func (b *Box) Sensors() ([]sensors.Reading, sensors.Source, time.Time) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	if time.Since(b.sensedAt) > stale {
		return nil, sensors.None, b.sensedAt
	}
	return b.sensors, b.sensorSource, b.sensedAt
}

// Track to historia jednego czujnika.
type Track struct {
	sensors.Reading
	ID    string     `json:"id"`
	Min   float64    `json:"min"`
	Max   float64    `json:"max"`
	Line  []*float64 `json:"line"` // średnie z równych kawałków, null tam, gdzie nie było odczytu
	Last  int64      `json:"last"`
	Limit float64    `json:"limit"` // temperatura graniczna, zero gdy nie ma progu
	Rail  []float64  `json:"rail"`  // dopuszczalny zakres napięcia albo null
}

// Tracks zbiera historię wszystkich czujników z podanego okresu.
func (b *Box) Tracks(from, to int64) ([]Track, error) {
	type sums struct {
		sum   [lineBuckets]float64
		count [lineBuckets]int
		track Track
	}
	found, recorded := map[string]*sums{}, map[string]*sums{} // recorded also knows older names of the same sensor
	err := b.samples.ReadAll(from, to, nil, func(at int64, values []record.Value) bool {
		i := min(int((at-from)*lineBuckets/max(to-from, 1)), lineBuckets-1)
		for _, value := range values {
			own, number := recorded[value.ID], float64(value.Value)
			if own == nil {
				reading, ok := sensors.Parse(value.ID)
				if !ok {
					continue
				}
				id := reading.ID()
				if own = found[id]; own == nil {
					own = &sums{track: Track{Reading: reading, ID: id, Min: number, Max: number, Limit: reading.Limit()}}
					if least, most, rail := reading.Rail(); rail {
						own.track.Rail = []float64{least, most}
					}
					found[id] = own
				}
				recorded[value.ID] = own
			}
			own.sum[i] += number
			own.count[i]++
			own.track.Min, own.track.Max = min(own.track.Min, number), max(own.track.Max, number)
			own.track.Value, own.track.Last = number, at
		}
		return true
	})
	tracks := make([]Track, 0, len(found))
	for _, own := range found {
		own.track.Line = make([]*float64, lineBuckets)
		for i, count := range own.count {
			if count > 0 {
				average := own.sum[i] / float64(count)
				own.track.Line[i] = &average
			}
		}
		tracks = append(tracks, own.track)
	}
	parts := []sensors.Part{sensors.CPU, sensors.GPU, sensors.RAM, sensors.Disk, sensors.Board, sensors.Battery}
	kinds := []sensors.Kind{sensors.Temperature, sensors.Voltage, sensors.Fan, sensors.Speed, sensors.Power, sensors.Clock, sensors.Level, sensors.Flag}
	slices.SortFunc(tracks, func(a, b Track) int {
		return cmp.Or(cmp.Compare(slices.Index(parts, a.Part), slices.Index(parts, b.Part)), cmp.Compare(a.Device, b.Device),
			cmp.Compare(slices.Index(kinds, a.Kind), slices.Index(kinds, b.Kind)), cmp.Compare(a.Name, b.Name))
	})
	return tracks, err
}
