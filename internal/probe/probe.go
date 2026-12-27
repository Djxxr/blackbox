// Package probe czyta z rejestrów temperaturę procesora oraz napięcia, wentylatory i temperatury płyty.
//
// Nie zna sterownika: dostaje Hardware, więc całość da się sprawdzić na udawanym sprzęcie. Układom na płycie
// zapisuje tylko to, bez czego nie da się czytać: numer rejestru, numer banku i zdjęcie blokady odczytu.
// Napięć ani zegarów nie zmienia i nie ma tu żadnej funkcji, która by to umiała. Prędkość wentylatorów zmienia tylko Drive
// z pliku drive.go, na znanych płytach i wyłącznie na polecenie pakietu cooling.
package probe

import (
	"strings"
	"time"

	"blackbox/internal/sensors"
)

type Bus int

const (
	ISA Bus = iota // układ czujników na płycie
	PCI            // rejestry procesora AMD
)

// Hardware to dostęp do sprzętu, który daje sterownik.
type Hardware interface {
	// Exclusive wykonuje `do`, gdy żaden inny program monitorujący nie używa tej samej magistrali.
	Exclusive(bus Bus, do func()) bool
	Slot(slot int) error // wybiera gniazdo układu: 0 to porty 2E i 2F, a 1 to 4E i 4F
	Allow() error        // pozwala czytać porty, które układ sam zadeklarował
	In(port uint16) (byte, error)
	Out(port uint16, value byte) error
	MSR(register uint32) (uint64, error)
	SMN(address uint32) (uint32, error)
}

// Identity to nazwy z BIOS-u i procesora. Od nich zależy, co znaczy które wejście układu.
type Identity struct {
	Vendor string // AuthenticAMD albo GenuineIntel
	CPU    string
	Maker  string // producent płyty
	Board  string
}

type Probe struct {
	hardware Hardware
	identity Identity
	chip     chip
	searched time.Time
	energy   energy
}

const searchAgain = 5 * time.Minute // nieznany układ nie zmieni się w znany co kilka sekund

func New(hardware Hardware, identity Identity) *Probe {
	return &Probe{hardware: hardware, identity: identity}
}

// Chip podaje nazwę rozpoznanego układu czujników albo pusty tekst.
func (p *Probe) Chip() string {
	if p.chip == nil {
		return ""
	}
	return p.chip.name()
}

// Read zwraca wszystko, co udało się odczytać.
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
		if !ok { // po uśpieniu układ potrafi wrócić z założoną blokadą, więc trzeba go znaleźć od nowa
			p.chip, p.searched = nil, time.Time{}
			return
		}
		readings = append(readings, p.name(raw)...)
	})
	return readings
}

// raw to odczyty według numerów wejść układu. Klucz to numer, którego używa też tabela płyt.
type raw struct {
	volts, degrees, turns map[int]float64
}

func newRaw() raw { return raw{map[int]float64{}, map[int]float64{}, map[int]float64{}} }

// name zamienia numery wejść na nazwy z tabeli płyt. Bez opisu płyty zostają tylko wejścia,
// które każdy producent podłącza tak samo, a napięcia o nieznanym przeliczniku są pomijane.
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

// believable odrzuca główne linie zasilacza z liczbami, przy których komputer by nie działał.
// To znak złego przelicznika, a nie awarii.
func believable(reading sensors.Reading) bool {
	limits := map[string][2]float64{"+12V": {9, 15}, "+5V": {3.75, 6.25}, "+3.3V": {2.5, 4.1}}
	if limit, main := limits[reading.Name]; main && reading.Kind == sensors.Voltage {
		return reading.Value > limit[0] && reading.Value < limit[1]
	}
	return reading.Kind != sensors.Fan || reading.Value > 0 // zero obrotów to zwykle puste złącze
}
