package cooling

import "time"

// Sample to nagrana chwila.
type Sample struct {
	At           time.Time
	Temperatures map[string]float64
}

// Preview mówi, co krzywa zrobiłaby na nagranych temperaturach.
type Preview struct {
	Line    []Dot   `json:"line"`
	Average float64 `json:"average"` // procent
	Most    float64 `json:"most"`
	RPM     int     `json:"rpm"`     // średnie, zero bez kalibracji
	Changes float64 `json:"changes"` // słyszalne zmiany na godzinę
	Full    float64 `json:"full"`    // minuty na pełnej prędkości
	Stopped float64 `json:"stopped"` // część czasu, w której stał
	Hours   float64 `json:"hours"`   // tyle nagrań przeszło przez krzywą
}

type Dot struct {
	At int64   `json:"at"`
	T  float64 `json:"t"`
	P  float64 `json:"p"`
}

const (
	longestGap = 2 * time.Minute // dłuższa przerwa to wyłączony komputer
	lineDots   = 400
	replayStep = 2 * time.Second
)

// Replay przepuszcza nagranie przez ten sam silnik, który steruje naprawdę.
func Replay(fan Fan, profile Profile, samples []Sample) Preview {
	var engine Engine
	var preview Preview
	var total, seconds, rpm, stopped, full float64
	changes, heard, rising := 0, -1.0, 0
	var before Sample
	every := max(1, len(samples)/lineDots)
	for i, sample := range samples {
		degrees, known := mix(fan, sample.Temperatures)
		if !known { // dziura w nagraniu to nie zepsuty czujnik
			continue
		}
		gap := sample.At.Sub(before.At)
		if before.At.IsZero() || gap > longestGap || gap <= 0 {
			engine = Engine{}
			engine.Next(fan, profile, sample.Temperatures, sample.At)
			heard, rising, before = engine.speed, 0, sample
			continue
		}
		speed := 0.0
		for at := before.At.Add(replayStep); ; at = at.Add(replayStep) { // między nagraniami silnik i tak pracuje
			if at.After(sample.At) {
				at = sample.At
			}
			speed = engine.Next(fan, profile, sample.Temperatures, at)
			if at.Equal(sample.At) {
				break
			}
		}
		// Jedno długie rozpędzanie to jedna zmiana, a nie dwadzieścia.
		direction := rising
		if speed-heard >= Audible {
			direction = 1
		} else if heard-speed >= Audible {
			direction = -1
		}
		if direction != rising && direction != 0 {
			changes++
			rising = direction
		}
		if direction == 1 && speed > heard || direction == -1 && speed < heard {
			heard = speed
		}
		length := gap.Seconds()
		seconds += length
		total += speed * length
		rpm += float64(fan.Calibration.RPM(speed)) * length
		if speed == 0 {
			stopped += length
		}
		if speed >= 99.5 {
			full += length
		}
		preview.Most = max(preview.Most, speed)
		if i%every == 0 {
			preview.Line = append(preview.Line, Dot{sample.At.UnixMilli(), degrees, speed})
		}
		before = sample
	}
	if preview.Line == nil {
		preview.Line = []Dot{}
	}
	if seconds > 0 {
		preview.Average, preview.RPM = total/seconds, int(rpm/seconds)
		preview.Changes, preview.Hours = float64(changes)/(seconds/3600), seconds/3600
		preview.Full, preview.Stopped = full/60, stopped/seconds
	}
	return preview
}
