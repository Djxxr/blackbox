package probe

import (
	"math"
	"strings"
	"time"

	"blackbox/internal/sensors"
)

const (
	amdTemperature = 0x00059800 // SMN: the temperature that drives the cooling
	amdUnit        = 0xc0010299
	amdEnergy      = 0xc001029b

	intelTarget  = 0x1a2 // the temperature from which the processor slows down
	intelPackage = 0x1b1
	intelUnit    = 0x606
	intelEnergy  = 0x611
)

// energy remembers the previous state of the counter, because the processor gives energy used, not power.
type energy struct {
	at    time.Time
	value uint32
	known bool
}

const longestEnergy = time.Minute // after a longer time the counter may have wrapped more than once

func (e *energy) watts(value uint32, unit float64, now time.Time) (float64, bool) {
	before := *e
	*e = energy{now, value, true}
	elapsed := now.Sub(before.at)
	if !before.known || elapsed <= 0 || elapsed > longestEnergy {
		return 0, false
	}
	return float64(value-before.value) * unit / elapsed.Seconds(), true // uint32 handles wrapping by itself
}

func (p *Probe) processor(now time.Time) []sensors.Reading {
	var readings []sensors.Reading
	add := func(kind sensors.Kind, name string, value float64) {
		readings = append(readings, sensors.Reading{Kind: kind, Part: sensors.CPU, Device: p.identity.CPU, Name: name, Value: value})
	}
	unit, counter := uint32(intelUnit), uint32(intelEnergy)
	switch p.identity.Vendor {
	case "AuthenticAMD":
		unit, counter = amdUnit, amdEnergy
		p.hardware.Exclusive(PCI, func() {
			if value, err := p.hardware.SMN(amdTemperature); err == nil && value != 0 && value != math.MaxUint32 {
				add(sensors.Temperature, "Tctl/Tdie", amdDegrees(value, p.identity.CPU))
			}
		})
	case "GenuineIntel":
		target, errTarget := p.hardware.MSR(intelTarget)
		status, errStatus := p.hardware.MSR(intelPackage)
		if limit := float64(target >> 16 & 0xff); errTarget == nil && errStatus == nil && limit > 50 {
			add(sensors.Temperature, "Package", limit-float64(status>>16&0x7f))
			if status&1 != 0 {
				add(sensors.Flag, sensors.Throttling, 1)
			}
		}
	default:
		return nil
	}
	units, errUnits := p.hardware.MSR(unit)
	used, errUsed := p.hardware.MSR(counter)
	if errUnits == nil && errUsed == nil {
		joules := math.Pow(0.5, float64(units>>8&0x1f))
		if watts, ok := p.energy.watts(uint32(used), joules, now); ok {
			add(sensors.Power, "Package", watts)
		}
	}
	return readings
}

// amdDegrees converts the register the way the k10temp driver in Linux does. The first Ryzens with an X in the name
// deliberately gave the fans a higher temperature, so it has to be subtracted.
func amdDegrees(value uint32, name string) float64 {
	degrees := float64(value>>21) / 8
	if value&(1<<19) != 0 || value&(3<<16) == 3<<16 {
		degrees -= 49
	}
	for model, offset := range map[string]float64{
		"1600X": 20, "1700X": 20, "1800X": 20, "2700X": 10, "Threadripper 19": 27, "Threadripper 29": 27,
	} {
		if strings.Contains(name, model) {
			return degrees - offset
		}
	}
	return degrees
}
