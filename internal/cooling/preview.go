package cooling

import "time"

// Sample is a recorded moment.
type Sample struct {
	At           time.Time
	Temperatures map[string]float64
}

// Preview says what the curve would have done on recorded temperatures.
type Preview struct {
	Line    []Dot   `json:"line"`
	Average float64 `json:"average"` // percent
	Most    float64 `json:"most"`
	RPM     int     `json:"rpm"`     // averages, zero without calibration
	Changes float64 `json:"changes"` // audible changes per hour
	Full    float64 `json:"full"`    // minutes at full speed
	Stopped float64 `json:"stopped"` // part of the time it stood still
	Hours   float64 `json:"hours"`   // this many recordings went through the curve
}

type Dot struct {
	At int64   `json:"at"`
	T  float64 `json:"t"`
	P  float64 `json:"p"`
}

const (
	longestGap = 2 * time.Minute // a longer gap is a computer that was off
	lineDots   = 400
	replayStep = 2 * time.Second
)

// Replay runs the recording through the same engine that controls for real.
func Replay(fan Fan, profile Profile, samples []Sample) Preview {
	var engine Engine
	var preview Preview
	var total, seconds, rpm, stopped, full float64
	changes, heard, rising := 0, -1.0, 0
	var before Sample
	every := max(1, len(samples)/lineDots)
	for i, sample := range samples {
		degrees, known := mix(fan, sample.Temperatures)
		if !known { // a hole in the recording isn't a broken sensor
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
		for at := before.At.Add(replayStep); ; at = at.Add(replayStep) { // the engine keeps working between recordings anyway
			if at.After(sample.At) {
				at = sample.At
			}
			speed = engine.Next(fan, profile, sample.Temperatures, at)
			if at.Equal(sample.At) {
				break
			}
		}
		// One long acceleration is one change, not twenty.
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
