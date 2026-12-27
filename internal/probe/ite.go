package probe

type iteModel struct {
	name string
	gain float64 // V per unit of the converter
	fans int
	echo bool // the chip confirms the chosen register, so it shows when someone changed it in the meantime
}

// Chips with banks that have to be switched are skipped on purpose.
var ites = map[uint16]iteModel{
	0x8613: {"ITE IT8613E", 0.012, 5, true},
	0x8620: {"ITE IT8620E", 0.012, 5, true},
	0x8625: {"ITE IT8625E", 0.011, 5, true},
	0x8628: {"ITE IT8628E", 0.012, 6, true},
	0x8631: {"ITE IT8631E", 0.012, 2, true},
	0x8638: {"ITE IT8638E", 0.012, 2, true},
	0x8686: {"ITE IT8686E", 0.012, 6, true},
	0x8688: {"ITE IT8688E", 0.012, 6, false},
	0x8689: {"ITE IT8689E", 0.012, 6, true},
	0x8696: {"ITE IT8696E", 0.012, 6, true},
	0x8721: {"ITE IT8721F", 0.012, 5, true},
	0x8728: {"ITE IT8728F", 0.012, 5, true},
	0x8771: {"ITE IT8771E", 0.012, 5, true},
	0x8772: {"ITE IT8772E", 0.012, 5, true},
}

type ite struct {
	hardware Hardware
	base     uint16
	model    iteModel
}

func (i *ite) name() string { return i.model.name }

func (i *ite) get(register byte) (byte, bool) {
	if i.hardware.Out(i.base+indexPort, register) != nil {
		return 0, false
	}
	value, err := i.hardware.In(i.base + dataPort)
	if err == nil && i.model.echo {
		selected, failure := i.hardware.In(i.base + indexPort)
		return value, failure == nil && selected == register
	}
	return value, err == nil
}

func (i *ite) read() (raw, bool) {
	result := newRaw()
	vendor, ok := i.get(0x58)
	setup, okSetup := i.get(0x00)
	if !ok || !okSetup || vendor != 0x90 && vendor != 0x7f || setup&0x10 == 0 {
		return result, false
	}
	for n := range 9 {
		if value, ok := i.get(0x20 + byte(n)); ok && value > 0 {
			result.volts[n] = float64(value) * i.model.gain
		}
	}
	for n := range 6 {
		if value, ok := i.get(0x29 + byte(n)); ok && int8(value) > 0 && int8(value) < 125 {
			result.degrees[n] = float64(int8(value))
		}
	}
	modes, _ := i.get(0x0c) // fans from the fourth on can be turned off in the chip
	enabled := []bool{true, true, true, modes&(1<<4) != 0, modes&(1<<5) != 0, modes&(1<<2) != 0}
	low, high := []byte{0x0d, 0x0e, 0x0f, 0x80, 0x82, 0x4c}, []byte{0x18, 0x19, 0x1a, 0x81, 0x83, 0x4d}
	for n := range i.model.fans {
		part, okLow := i.get(low[n])
		rest, okHigh := i.get(high[n])
		if count := int(rest)<<8 | int(part); enabled[n] && okLow && okHigh && count > 0x3f && count < 0xffff {
			result.turns[n] = fanClock / float64(count*2)
		}
	}
	return result, true
}

func (i *ite) usual() layout {
	return layout{
		volts: []input{{7, 2, "+3V Standby"}, {8, 2, "CMOS Battery"}},
		turns: numbered("Fan", i.model.fans),
	}
}
