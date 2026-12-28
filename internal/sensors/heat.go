package sensors

type Hot struct {
	From, To  int64
	Part      Part
	Device    string
	Peak      float64 // °C, zero when only throttling is known
	Throttled bool
}

var limits = map[Part]float64{CPU: 95, GPU: 87, Disk: 70}

const (
	heatGap      = 60_000
	heatShortest = 60_000
)

func (r Reading) Limit() float64 {
	if r.Kind != Temperature || hotSpot.MatchString(r.Name) {
		return 0
	}
	return limits[r.Part]
}

func (r Reading) hot() bool {
	limit := r.Limit()
	return limit > 0 && r.Value >= limit || r.Kind == Flag && r.Name == Throttling && r.Value > 0
}

type HeatFinder struct {
	found   []Hot
	current map[Part]*Hot
}

func (f *HeatFinder) Add(at int64, readings []Reading) {
	if f.current == nil {
		f.current = map[Part]*Hot{}
	}
	for part, hot := range f.current {
		if at-hot.To > heatGap {
			f.close(part)
		}
	}
	for _, reading := range readings {
		if !reading.hot() {
			continue
		}
		hot := f.current[reading.Part]
		if hot == nil {
			hot = &Hot{From: at, Part: reading.Part, Device: reading.Device}
			f.current[reading.Part] = hot
		}
		hot.To = at
		if reading.Kind == Flag {
			hot.Throttled = true
		} else if reading.Value > hot.Peak {
			hot.Peak, hot.Device = reading.Value, reading.Device
		}
	}
}

func (f *HeatFinder) close(part Part) {
	if hot := f.current[part]; hot != nil && hot.To-hot.From >= heatShortest {
		f.found = append(f.found, *hot)
	}
	delete(f.current, part)
}

func (f *HeatFinder) Periods() []Hot {
	for _, part := range []Part{CPU, GPU, Disk} {
		f.close(part)
	}
	return f.found
}

func Hottest(readings []Reading, part Part) (Reading, bool) {
	var best Reading
	for _, reading := range readings {
		if reading.Part == part && reading.Limit() > 0 && reading.Value > best.Value {
			best = reading
		}
	}
	return best, best.Value > 0
}
