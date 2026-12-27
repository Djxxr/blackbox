package sensors

// Hot to okres, w którym część komputera była na granicy temperatury.
type Hot struct {
	From, To  int64
	Part      Part
	Device    string
	Peak      float64 // °C, zero gdy wiadomo tylko o throttlingu
	Throttled bool    // GPU sam zgłosił, że zwalnia przez temperaturę
}

// Od tych temperatur podzespoły zwykle same zwalniają. Hot spot GPU i pamięci bywa wyższy i to normalne.
var limits = map[Part]float64{CPU: 95, GPU: 87, Disk: 70}

const (
	heatGap      = 60_000 // milisekundy, krótsza przerwa nie kończy okresu
	heatShortest = 60_000 // chwilowy skok to nie przegrzewanie
)

// Limit podaje próg temperatury dla czujnika albo zero, gdy żaden nie ma sensu.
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

// HeatFinder ogląda odczyty po kolei, tak jak slow.Finder ogląda pomiary.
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

// Periods kończy szukanie.
func (f *HeatFinder) Periods() []Hot {
	for _, part := range []Part{CPU, GPU, Disk} {
		f.close(part)
	}
	return f.found
}

// Hottest zwraca najwyższą temperaturę danej części, bez hot spotów.
func Hottest(readings []Reading, part Part) (Reading, bool) {
	var best Reading
	for _, reading := range readings {
		if reading.Part == part && reading.Limit() > 0 && reading.Value > best.Value {
			best = reading
		}
	}
	return best, best.Value > 0
}
