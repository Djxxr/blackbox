// Package probe reads from registers the temperature of the processor and the voltages, fans and temperatures of the board.
package probe

import (
	"strings"
	"time"

	"blackbox/internal/sensors"
)

type Bus int

const (
	ISA Bus = iota
	PCI
)

type Hardware interface {
	Exclusive(bus Bus, do func()) bool
	Slot(slot int) error // chooses the socket of the chip: 0 is ports 2E and 2F, 1 is 4E and 4F
	Allow() error
	In(port uint16) (byte, error)
	Out(port uint16, value byte) error
	MSR(register uint32) (uint64, error)
	SMN(address uint32) (uint32, error)
}

type Identity struct {
	Vendor string
	CPU    string
	Maker  string
	Board  string
}

type Probe struct {
	hardware Hardware
	identity Identity
	chip     chip
	searched time.Time
	energy   energy
}

const searchAgain = 5 * time.Minute

func New(hardware Hardware, identity Identity) *Probe {
	return &Probe{hardware: hardware, identity: identity}
}

func (p *Probe) Chip() string {
	if p.chip == nil {
		return ""
	}
	return p.chip.name()
}

func (p *Probe) Read(now time.Time) []sensors.Reading {
	readings := p.processor(now)
	p.hardware.Exclusive(ISA, func() {
		if p.chip == nil && (p.searched.IsZero() || now.Sub(p.searched) > searchAgain) {
			p.searched = now
			p.chip = p.find()
		}
		if p.chip == nil {
			return
		}
		raw, ok := p.chip.read()
		if !ok { // after sleep the chip may come back locked, so it has to be found anew
			p.chip, p.searched = nil, time.Time{}
			return
		}
		readings = append(readings, p.name(raw)...)
	})
	return readings
}

type raw struct {
	volts, degrees, turns map[int]float64
}

func newRaw() raw { return raw{map[int]float64{}, map[int]float64{}, map[int]float64{}} }

func (p *Probe) name(raw raw) []sensors.Reading {
	layout, known := boards()[strings.ToUpper(p.identity.Board)]
	if !known {
		layout = p.chip.usual()
	}
	var readings []sensors.Reading
	add := func(kind sensors.Kind, inputs []input, values map[int]float64) {
		for _, input := range inputs {
			if value, ok := values[input.index]; ok {
				reading := sensors.Reading{Kind: kind, Part: sensors.Board, Device: p.chip.name(), Name: input.name, Value: value * input.factor}
				if believable(reading) {
					readings = append(readings, reading)
				}
			}
		}
	}
	add(sensors.Voltage, layout.volts, raw.volts)
	add(sensors.Temperature, layout.degrees, raw.degrees)
	add(sensors.Fan, layout.turns, raw.turns)
	return readings
}

func believable(reading sensors.Reading) bool {
	limits := map[string][2]float64{"+12V": {9, 15}, "+5V": {3.75, 6.25}, "+3.3V": {2.5, 4.1}}
	if limit, main := limits[reading.Name]; main && reading.Kind == sensors.Voltage {
		return reading.Value > limit[0] && reading.Value < limit[1]
	}
	return reading.Kind != sensors.Fan || reading.Value > 0 // zero RPM is usually an empty header
}
