package probe

import (
	"errors"
	"math"
	"testing"
	"time"

	"blackbox/internal/sensors"
)

// fake pretends to be the chip on the board and the processor. It also records every write to sensor registers.
type fake struct {
	family    string // "ite", "nuvoton" albo "paged"
	id        uint16
	base      uint16
	lock      byte
	registers map[uint16]byte
	msr       map[uint32]uint64
	smn       uint32

	slot, unlocked int
	keys           []byte
	open           bool
	index, device  byte
	runtime, bank  byte
	page           byte
	allowed        bool
	driven         bool // writes stay, as in a real chip
	written        []uint16
	strange        []uint16 // ports nobody should touch
}

func (f *fake) Exclusive(_ Bus, do func()) bool { do(); return true }
func (f *fake) Slot(slot int) error             { f.slot, f.open, f.keys = slot, false, nil; return nil }
func (f *fake) Allow() error                    { f.allowed = true; return nil }
func (f *fake) SMN(uint32) (uint32, error) {
	if f.smn == 0 {
		return 0, errors.New("none")
	}
	return f.smn, nil
}
func (f *fake) MSR(register uint32) (uint64, error) {
	if value, ok := f.msr[register]; ok {
		return value, nil
	}
	return 0, errors.New("none")
}

func (f *fake) Out(port uint16, value byte) error {
	switch {
	case port == 0x2e && f.slot == 0:
		if f.open {
			if f.family != "ite" && value == 0xaa {
				f.open = false
			}
			f.index = value
			return nil
		}
		f.keys = append(f.keys, value)
		if wanted := map[string]string{"ite": "\x87\x01\x55\x55"}[f.family]; f.family == "ite" && len(f.keys) >= 4 && string(f.keys[len(f.keys)-4:]) == wanted ||
			f.family != "ite" && len(f.keys) >= 2 && string(f.keys[len(f.keys)-2:]) == "\x87\x87" {
			f.open, f.keys = true, nil
		}
	case port == 0x2f && f.slot == 0 && f.open:
		switch f.index {
		case 0x07:
			f.device = value
		case 0x28:
			f.lock = value
			f.unlocked++
		case 0x02:
			f.open = false
		default:
			f.written = append(f.written, uint16(f.index))
		}
	case port == 0x4e || port == 0x4f || port == 0x2e || port == 0x2f: // the second socket is empty
	case f.allowed && port == f.base+pagePort && f.family == "paged":
		f.page = value
	case f.allowed && port == f.base+indexPort:
		f.runtime = value
	case f.allowed && port == f.base+dataPort:
		if f.family == "nuvoton" && f.runtime == 0x4e {
			f.bank = value
		} else {
			address := uint16(f.runtime)
			if f.family == "nuvoton" {
				address |= uint16(f.bank) << 8
				if address&0xff == 0x09 && f.registers[address-7]&nuvotonByItself != 0 {
					return nil // in control by itself, the chip ignores speeds from a program
				}
			}
			f.written = append(f.written, address)
			if f.driven {
				f.registers[address] = value
			}
		}
	default:
		f.strange = append(f.strange, port)
	}
	return nil
}

func (f *fake) In(port uint16) (byte, error) {
	switch {
	case port == 0x2f && f.slot == 0 && f.open:
		wanted := map[string]byte{"ite": 0x04}[f.family]
		if f.family != "ite" {
			wanted = 0x0b
		}
		switch f.index {
		case 0x20:
			return byte(f.id >> 8), nil
		case 0x21:
			return byte(f.id), nil
		case 0x28:
			return f.lock, nil
		case 0x60, 0x61:
			if f.device == wanted {
				return byte(f.base >> (8 * (0x61 - f.index))), nil
			}
		}
		return 0xff, nil
	case port == 0x2f || port == 0x4f:
		return 0xff, nil
	case f.allowed && port == f.base+pagePort && f.family == "paged":
		if f.page == 0 && f.bank == 0 {
			f.bank = 1
			f.page = pageReleased
		}
		return f.page, nil
	case f.allowed && port == f.base+indexPort:
		return f.runtime, nil
	case f.allowed && port == f.base+dataPort:
		address := uint16(f.runtime)
		if f.family == "nuvoton" {
			address |= uint16(f.bank) << 8
		} else if f.family == "paged" {
			address |= uint16(f.page) << 8
		}
		return f.registers[address], nil
	}
	f.strange = append(f.strange, port)
	return 0xff, nil
}

func (f *fake) check(t *testing.T) {
	t.Helper()
	if len(f.strange) > 0 || len(f.written) > 0 {
		t.Errorf("someone else's ports %x touched or registers %x written", f.strange, f.written)
	}
	if f.open {
		t.Error("the chip stayed in configuration mode")
	}
}

func values(readings []sensors.Reading) map[string]float64 {
	found := map[string]float64{}
	for _, reading := range readings {
		found[string(reading.Part)+" "+reading.Name] = math.Round(reading.Value*100) / 100
	}
	return found
}

func expect(t *testing.T, got, want map[string]float64) {
	t.Helper()
	for name, value := range want {
		if have, ok := got[name]; !ok || math.Abs(have-value) > 0.011 {
			t.Errorf("%s: should be %v, is %v", name, value, have)
		}
	}
	if len(got) != len(want) {
		t.Errorf("there should be %d readings, there are %d: %v", len(want), len(got), got)
	}
}

func TestGigabyteWithRyzen(t *testing.T) {
	hardware := &fake{
		family: "ite", id: 0x8688, base: 0x0a40, smn: 498 << 21, // 62.25 degrees
		msr: map[uint32]uint64{amdUnit: 16 << 8, amdEnergy: 1000},
		registers: map[uint16]byte{
			0x58: 0x90, 0x00: 0x11, 0x0c: 1 << 4,
			0x20: 100, 0x21: 168, 0x22: 168, 0x23: 168, 0x24: 90, 0x25: 75, 0x26: 113, 0x27: 139, 0x28: 128,
			0x29: 35, 0x2a: 0x80, 0x2b: 61, 0x2c: 38, 0x2d: 45, 0x2e: 50,
			0x0d: 0xa3, 0x18: 0x02, 0x0e: 0xff, 0x19: 0xff, 0x82: 0x10, 0x83: 0x03,
		},
	}
	probe := New(hardware, Identity{Vendor: "AuthenticAMD", CPU: "AMD Ryzen 7 5800X 8-Core Processor", Maker: "Gigabyte Technology Co., Ltd.", Board: "B550 AORUS ELITE V2"})
	start := time.Now()
	probe.Read(start)
	hardware.msr[amdEnergy] = 1000 + 65536*100 // a hundred joules in two seconds
	got := probe.Read(start.Add(2 * time.Second))
	expect(t, values(got), map[string]float64{
		"cpu Tctl/Tdie": 62.25, "cpu Package": 50,
		"board Vcore": 1.2, "board +3.3V": 3.33, "board +12V": 12.1, "board +5V": 5.04, "board Vcore SoC": 1.08, "board VDDP": 0.9,
		"board DIMM": 1.36, "board +3V Standby": 3.34, "board CMOS Battery": 3.07,
		"board System #1": 35, "board CPU": 61, "board PCIe x16": 38, "board VRM MOS": 45, "board Chipset": 50,
		"board CPU Fan": 1000,
	})
	if probe.Chip() != "ITE IT8688E" {
		t.Error(probe.Chip())
	}
	hardware.check(t)
}

func TestNuvotonIsUnlockedOnlyForReading(t *testing.T) {
	hardware := &fake{
		family: "nuvoton", id: 0xd42b, base: 0x0290, lock: 0x10,
		registers: map[uint16]byte{
			0x804f: 0x5c, 0x004f: 0xa3, 0x5d: 1,
			0x480: 75, 0x481: 126, 0x482: 209, 0x483: 208, 0x484: 126, 0x487: 210, 0x488: 200,
			0x490: 33, 0x491: 52, 0x4b2: 42, 0x4b3: 6,
		},
		msr: map[uint32]uint64{intelTarget: 100 << 16, intelPackage: 38<<16 | 1},
	}
	probe := New(hardware, Identity{Vendor: "GenuineIntel", CPU: "Intel Core i7", Maker: "ASUSTeK COMPUTER INC.", Board: "unknown board"})
	expect(t, values(probe.Read(time.Now())), map[string]float64{
		"cpu Package": 62, "cpu Thermal throttling": 1,
		"board AVCC": 3.34, "board +3.3V": 3.33, "board +3V Standby": 3.36, "board CMOS Battery": 3.2, "board System": 33, "board Fan #2": 1000,
	})
	if hardware.lock != 0 || hardware.unlocked != 1 {
		t.Error("the lock should have disappeared once")
	}
	hardware.check(t)

	delete(hardware.registers, 0x804f) // after sleep the chip stopped answering
	hardware.lock = 0x10
	probe.Read(time.Now())
	hardware.registers[0x804f] = 0x5c
	if got := values(probe.Read(time.Now())); got["board +3.3V"] == 0 || hardware.unlocked != 2 {
		t.Errorf("the chip should have been found again: %v", got)
	}
}

func TestPagedNuvoton(t *testing.T) {
	hardware := &fake{family: "paged", id: 0xd592, base: 0x0a20, page: pageReleased, registers: map[uint16]byte{
		0x120: 0x3f, 0x121: 0x00, 0x122: 0x3f, 0x123: 0x00, 0x124: 0x48, 0x125: 0x00, 0x130: 0xd0, 0x131: 0x00,
		0x100: 55, 0x101: 0x80, 0x102: 34, 0x140: 0x04, 0x141: 0x4c,
	}}
	probe := New(hardware, Identity{Maker: "Micro-Star International Co., Ltd.", Board: "MAG B550"})
	expect(t, values(probe.Read(time.Now())), map[string]float64{
		"board +12V": 12.1, "board +5V": 5.04, "board Vcore": 1.15, "board +3.3V": 3.33, "board CPU": 55.5, "board System": 34, "board CPU Fan": 1100,
	})
	hardware.check(t)
}

func TestNoChipIsNotAProblem(t *testing.T) {
	hardware := &fake{family: "ite", id: 0xffff}
	probe := New(hardware, Identity{Maker: "Dell Inc."})
	if got := probe.Read(time.Now()); len(got) != 0 || probe.Chip() != "" {
		t.Error(got)
	}
	hardware.check(t)
}

func TestAMDTemperature(t *testing.T) {
	for _, one := range []struct {
		value uint32
		name  string
		want  float64
	}{{400 << 21, "Ryzen 5 3600", 50}, {800<<21 | 1<<19, "Ryzen 9 7900X", 51}, {800<<21 | 3<<16, "Ryzen 7 5700G", 51}, {560 << 21, "Ryzen 7 2700X", 60}} {
		if got := amdDegrees(one.value, one.name); got != one.want {
			t.Errorf("%s: %v", one.name, got)
		}
	}
}

func TestEnergyCounterWrapsAround(t *testing.T) {
	var counter energy
	now := time.Now()
	counter.watts(math.MaxUint32-99, 1, now)
	if watts, ok := counter.watts(100, 1, now.Add(2*time.Second)); !ok || watts != 100 {
		t.Error(watts, ok)
	}
	if _, ok := counter.watts(200, 1, now.Add(time.Hour)); ok {
		t.Error("power can't be worked out after a long gap")
	}
}

func TestBoardsAreReadable(t *testing.T) {
	if len(boards()) < 150 {
		t.Error(len(boards()))
	}
	for name, board := range boards() {
		for _, input := range append(append(board.volts, board.degrees...), board.turns...) {
			if input.name == "" || input.factor <= 0 || input.factor > 20 || input.index > 30 {
				t.Errorf("%s: %+v", name, input)
			}
		}
	}
}
