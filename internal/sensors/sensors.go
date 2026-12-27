// Package sensors reads temperatures, voltages, fans, power draw and the battery.
//
// Linux makes them available itself. Windows without a driver in the kernel gives only the GPU and the battery.
// The rest comes from the Blackbox Sensors service with the PawnIO driver, if the user installed it,
// or from LibreHardwareMonitor or HWiNFO, if one of them is running.
package sensors

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"blackbox/internal/graphics"
)

type Kind string

const (
	Temperature Kind = "temperature" // °C
	Voltage     Kind = "voltage"     // V
	Fan         Kind = "fan"         // RPM
	Speed       Kind = "speed"       // percent of the fan's power
	Power       Kind = "power"       // W
	Clock       Kind = "clock"       // MHz
	Level       Kind = "level"       // percent, e.g. charge
	Flag        Kind = "flag"        // 1 when something is happening, e.g. throttling
)

// Part is the same part of the computer that the diagram in the window shows.
type Part string

const (
	CPU     Part = "cpu"
	GPU     Part = "gpu"
	RAM     Part = "ram"
	Disk    Part = "disk"
	Board   Part = "board"
	Battery Part = "power"
)

type Reading struct {
	Kind   Kind    `json:"kind"`
	Part   Part    `json:"part"`
	Device string  `json:"device"`
	Name   string  `json:"name"`
	Value  float64 `json:"value"`
}

// Names the rest of the program relies on.
const (
	Throttling = "Thermal throttling"
	Charge     = "Charge"
	Health     = "Health"
)

const (
	separator = "|"
	longest   = 60 // characters in one name
	mostAll   = 200
)

// ID describes a sensor precisely enough to tell from the recording alone what it was.
func (r Reading) ID() string {
	return strings.Join([]string{string(r.Kind), string(r.Part), clean(r.Device), clean(r.Name)}, separator)
}

// Parse odwraca ID.
func Parse(id string) (Reading, bool) {
	parts := strings.Split(id, separator)
	if len(parts) != 4 {
		return Reading{}, false
	}
	name := parts[3]
	for old, now := range renamed {
		if rest, ok := strings.CutPrefix(name, old); ok && (rest == "" || rest[0] == ' ') {
			name = now + rest
		}
	}
	return Reading{Kind: Kind(parts[0]), Part: Part(parts[1]), Device: parts[2], Name: name}, true
}

// renamed holds the names from recordings made when the sources were in Polish.
var renamed = map[string]string{
	"Temperatura": "Temperature", "Wentylator": "Fan", "Pobór mocy": "Power draw", "Zegar": "Clock", "Średni zegar": "Average clock", "Napięcie": "Voltage",
}

func clean(text string) string {
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, separator, " ")), " ")
	if runes := []rune(text); len(runes) > longest {
		text = string(runes[:longest])
	}
	return text
}

// Source says where the additional sensors came from.
type Source string

const (
	None    Source = ""
	Driver  Source = "PawnIO"
	Libre   Source = "LibreHardwareMonitor"
	HWiNFO  Source = "HWiNFO"
	System  Source = "system"
	retryIn        = time.Minute
)

// Reader remembers handles, and also that the external program isn't there, so as not to ask it all the time.
type Reader struct {
	native  *native
	silent  time.Time
	address string // to be replaced in tests
}

func New() *Reader { return &Reader{native: newNative(), address: libreAddress} }

// Read returns all available readings. `outside` allows a look into LibreHardwareMonitor and HWiNFO,
// but only when our own service isn't there.
func (r *Reader) Read(outside bool) ([]Reading, Source) {
	own := r.native.read()
	source := None
	if HasBoard {
		source = System
	}
	var others []Reading
	if shared, ok := ReadShared(); ok && len(shared.Readings) > 0 {
		return merge(own, shared.Readings), Driver
	}
	if outside && !HasBoard && time.Since(r.silent) > retryIn {
		if others = hwinfo(); len(others) > 0 {
			source = HWiNFO
		} else if others = libre(r.address); len(others) > 0 {
			source = Libre
		} else {
			r.silent = time.Now()
		}
	}
	return merge(own, others), source
}

// Wake makes the external program be asked right away, e.g. when the user has just started it.
func (r *Reader) Wake() { r.silent = time.Time{} }

// Thresholds set in the chips and readings of single cores are noise: there would be dozens of them.
var (
	thresholds = regexp.MustCompile(`(?i)distance|limit|warning|critical|threshold|resolution|tjmax|\bVID\b`)
	oneCore    = regexp.MustCompile(`(?i)^(cpu )?([pe]-?)?core #? ?\d+`)
	hotSpot    = regexp.MustCompile(`(?i)hot ?spot|memory`)
)

// merge joins the sources. Our own measurement comes first, because it is always there, and the other only completes it.
func merge(own, others []Reading) []Reading {
	type place struct {
		kind Kind
		part Part
	}
	known := map[place]bool{}
	for _, reading := range own {
		known[place{reading.Kind, reading.Part}] = true
	}
	cards := graphics.Cards()
	discrete := len(cards) > 0 && !cards[0].Inside
	seen := map[string]bool{}
	result := []Reading{}
	for i, reading := range append(slices.Clone(own), others...) {
		foreign := i >= len(own)
		if foreign && reading.Part == GPU && discrete && graphics.Inside(reading.Device) { // next to a strong card an integrated one would only confuse
			continue
		}
		if foreign && known[place{reading.Kind, reading.Part}] && !hotSpot.MatchString(reading.Name) {
			continue
		}
		if !reading.sensible() || seen[reading.ID()] || thresholds.MatchString(reading.Name) || oneCore.MatchString(reading.Name) {
			continue
		}
		seen[reading.ID()] = true
		result = append(result, reading)
	}
	order := []Part{CPU, GPU, RAM, Disk, Board, Battery}
	slices.SortStableFunc(result, func(a, b Reading) int {
		return cmp.Compare(slices.Index(order, a.Part), slices.Index(order, b.Part))
	})
	return result[:min(len(result), mostAll)]
}

var mainRail = regexp.MustCompile(`(?i)^\+?12 ?v$`)

// Rail gives the allowed range of the 12 V line from the power supply: 5% each way, as in the ATX standard.
func (r Reading) Rail() (least, most float64, ok bool) {
	return 11.4, 12.6, r.Kind == Voltage && r.Part == Board && mainRail.MatchString(r.Name)
}

// sensible rejects values given by sensors that aren't connected.
func (r Reading) sensible() bool {
	value := r.Value
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return false
	}
	switch r.Kind {
	case Temperature:
		return value > 0 && value < 125
	case Voltage:
		return value > 0.05 && value < 60
	case Fan:
		return value >= 0 && value < 20_000
	case Speed, Level:
		return value >= 0 && value <= 110
	case Power:
		return value >= 0 && value < 2000
	case Clock:
		return value > 0 && value < 20_000
	case Flag:
		return true
	}
	return false
}
