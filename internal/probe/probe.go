// Package probe reads from registers the temperature of the processor and the voltages, fans and temperatures of the board.
//
// It doesn't know the driver: it gets Hardware, so everything can be checked on fake hardware. To the chips on the board
// it writes only what reading is impossible without: the register number, the bank number and the read unlock.
// It doesn't change voltages or clocks, and there is no function here that could. The speed of fans is changed only by Drive
// from drive.go, on known boards and only when package cooling asks.
package probe

import (
	"strings"
	"time"

	"blackbox/internal/sensors"
)

type Bus int

const (
	ISA Bus = iota // the sensor chip on the board
	PCI            // registers of an AMD processor
)

// Hardware is the access to hardware that the driver gives.
type Hardware interface {
	// Exclusive does `do` when no other monitoring program uses the same bus.
	Exclusive(bus Bus, do func()) bool
	Slot(slot int) error // chooses the socket of the chip: 0 is ports 2E and 2F, 1 is 4E and 4F
	Allow() error        // allows reading the ports the chip itself declared
	In(port uint16) (byte, error)
	Out(port uint16, value byte) error
	MSR(register uint32) (uint64, error)
	SMN(address uint32) (uint32, error)
}

// Identity is the names from the BIOS and the processor. They decide what each input of the chip means.
type Identity struct {
	Vendor string // AuthenticAMD albo GenuineIntel
	CPU    string
	Maker  string // manufacturer of the board
	Board  string
}

type Probe struct {
	hardware Hardware
	identity Identity
	chip     chip
	searched time.Time
	energy   energy
}

const searchAgain = 5 * time.Minute // an unknown chip won't turn into a known one every few seconds

func New(hardware Hardware, identity Identity) *Probe {
	return &Probe{hardware: hardware, identity: identity}
}

// Chip gives the name of the recognized sensor chip or empty text.
func (p *Probe) Chip() string {
	if p.chip == nil {
		return ""
	}
	return p.chip.name()
}

// Read returns everything that could be read.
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

// raw is readings by the numbers of the chip's inputs. The key is the number the board table uses too.
type raw struct {
	volts, degrees, turns map[int]float64
}

func newRaw() raw { return raw{map[int]float64{}, map[int]float64{}, map[int]float64{}} }

// name turns input numbers into names from the board table. Without a description of the board only those inputs stay
// that every manufacturer connects the same way, and voltages with an unknown scale are skipped.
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

// believable rejects the main lines of the power supply with numbers at which the computer wouldn't work.
// That is a sign of a wrong scale, not of a fault.
func believable(reading sensors.Reading) bool {
	limits := map[string][2]float64{"+12V": {9, 15}, "+5V": {3.75, 6.25}, "+3.3V": {2.5, 4.1}}
	if limit, main := limits[reading.Name]; main && reading.Kind == sensors.Voltage {
		return reading.Value > limit[0] && reading.Value < limit[1]
	}
	return reading.Kind != sensors.Fan || reading.Value > 0 // zero RPM is usually an empty header
}
