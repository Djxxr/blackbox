package probe

import "fmt"

type nuvotonModel struct {
	name  string
	fans  int
	locks bool // the chip blocks reading sensors until it is unlocked
	paged bool // the NCT668x family has completely different registers
}

// The identifier is two bytes: chip and version.
var nuvotons = map[uint16]nuvotonModel{
	0xc732: {name: "Nuvoton NCT6683D", paged: true},
	0xd440: {name: "Nuvoton NCT6686D", paged: true},
	0xd441: {name: "Nuvoton NCT6686D", paged: true},
	0xd592: {name: "Nuvoton NCT6687D", paged: true},
	0xc803: {name: "Nuvoton NCT6791D", fans: 6, locks: true},
	0xc911: {name: "Nuvoton NCT6792D", fans: 6, locks: true},
	0xc913: {name: "Nuvoton NCT6792D", fans: 6, locks: true},
	0xd121: {name: "Nuvoton NCT6793D", fans: 6, locks: true},
	0xd352: {name: "Nuvoton NCT6795D", fans: 6, locks: true},
	0xd423: {name: "Nuvoton NCT6796D", fans: 6, locks: true},
	0xd42a: {name: "Nuvoton NCT6796D-R", fans: 7, locks: true},
	0xd42b: {name: "Nuvoton NCT6798D", fans: 7, locks: true},
	0xd451: {name: "Nuvoton NCT6797D", fans: 7, locks: true},
	0xd802: {name: "Nuvoton NCT6799D", fans: 7, locks: true},
	0xd806: {name: "Nuvoton NCT6701D", fans: 7, locks: true},
}

const (
	indexPort = 5
	dataPort  = 6
	fanClock  = 1.35e6 // the counter counts pulses of this clock between rotations
)

// nuvoton is the NCT677x and NCT679x family: registers divided into banks.
type nuvoton struct {
	hardware Hardware
	base     uint16
	model    nuvotonModel
}

func (n *nuvoton) name() string { return n.model.name }

func (n *nuvoton) get(address uint16) (byte, bool) {
	for _, write := range [][2]byte{{indexPort, 0x4e}, {dataPort, byte(address >> 8)}, {indexPort, byte(address)}} {
		if n.hardware.Out(n.base+uint16(write[0]), write[1]) != nil {
			return 0, false
		}
	}
	value, err := n.hardware.In(n.base + dataPort)
	return value, err == nil
}

func (n *nuvoton) read() (raw, bool) {
	result := newRaw()
	high, _ := n.get(0x804f)
	low, _ := n.get(0x004f)
	if high != 0x5c || low != 0xa3 { // the manufacturer's mark
		return result, false
	}
	for i := range 16 {
		if value, ok := n.get(0x480 + uint16(i)); ok && value > 0 {
			result.volts[i] = float64(value) * 0.008
		}
	}
	if control, _ := n.get(0x5d); control&1 == 0 {
		delete(result.volts, 8) // measuring the CMOS battery is turned off
	}
	// Numbers as in the board table: 1 is CPUTIN, 2 is SYSTIN, and then AUXTIN.
	for index, address := range map[int]uint16{1: 0x491, 2: 0x490, 3: 0x492, 4: 0x493, 5: 0x494, 6: 0x495} {
		if value, ok := n.get(address); ok && int8(value) > 0 && int8(value) < 125 {
			result.degrees[index] = float64(int8(value))
		}
	}
	for i, address := range []uint16{0x4b0, 0x4b2, 0x4b4, 0x4b6, 0x4b8, 0x4ba, 0x4cc}[:n.model.fans] {
		high, okHigh := n.get(address)
		low, okLow := n.get(address + 1)
		if count := int(high)<<5 | int(low&0x1f); okHigh && okLow && count >= 0x15 && count < 0x1fff {
			result.turns[i] = fanClock / float64(count)
		}
	}
	return result, true
}

func (n *nuvoton) usual() layout {
	return layout{
		volts:   []input{{2, 2, "AVCC"}, {3, 2, "+3.3V"}, {7, 2, "+3V Standby"}, {8, 2, "CMOS Battery"}},
		degrees: []input{{2, 1, "System"}},
		turns:   numbered("Fan", n.model.fans),
	}
}

// pagedNuvoton is the NCT668x family, common on MSI boards.
type pagedNuvoton struct {
	hardware Hardware
	base     uint16
	model    nuvotonModel
}

const (
	pagePort     = 4
	pageReleased = 0xff
	pageTries    = 200
	pagedFans    = 8
)

func (n *pagedNuvoton) name() string { return n.model.name }

func (n *pagedNuvoton) get(address uint16) (byte, bool) {
	// The board's internal controller uses the same ports, so we have to wait until it frees them.
	free := false
	for range pageTries {
		if page, err := n.hardware.In(n.base + pagePort); err != nil {
			return 0, false
		} else if page == pageReleased {
			free = true
			break
		}
	}
	if !free {
		return 0, false
	}
	defer n.hardware.Out(n.base+pagePort, pageReleased)
	if n.hardware.Out(n.base+pagePort, byte(address>>8)) != nil || n.hardware.Out(n.base+indexPort, byte(address)) != nil {
		return 0, false
	}
	value, err := n.hardware.In(n.base + dataPort)
	return value, err == nil
}

func (n *pagedNuvoton) pair(address uint16) (high, low byte, ok bool) {
	high, okHigh := n.get(address)
	low, okLow := n.get(address + 1)
	return high, low, okHigh && okLow
}

func (n *pagedNuvoton) read() (raw, bool) {
	result := newRaw()
	answered := false
	for i, factor := range []float64{12, 5, 1, 1, 2, 1, 1, 1, 1} {
		if high, low, ok := n.pair(0x120 + uint16(2*i)); ok && high != 0xff && high|low != 0 {
			answered = true
			result.volts[i] = float64(int(high)<<4|int(low>>4)) / 1000 * factor
		}
	}
	for i := range 7 {
		if high, low, ok := n.pair(0x100 + uint16(2*i)); ok && int8(high) > 0 && int8(high) < 125 {
			answered = true
			result.degrees[i] = float64(int8(high)) + float64(low>>7)/2
		}
	}
	for i := range pagedFans {
		if high, low, ok := n.pair(0x140 + uint16(2*i)); ok && high != 0xff {
			result.turns[i] = float64(int(high)<<8 | int(low))
		}
	}
	return result, answered
}

func (n *pagedNuvoton) usual() layout {
	return layout{
		volts:   []input{{0, 1, "+12V"}, {1, 1, "+5V"}, {2, 1, "Vcore"}, {4, 1, "DIMM"}, {8, 1, "+3.3V"}},
		degrees: []input{{0, 1, "CPU"}, {1, 1, "System"}, {2, 1, "VRM MOS"}, {3, 1, "Chipset"}},
		turns:   append([]input{{0, 1, "CPU Fan"}, {1, 1, "Pump Fan"}}, numbered("Fan", pagedFans)[2:]...),
	}
}

func numbered(name string, count int) []input {
	inputs := make([]input, count)
	for i := range inputs {
		inputs[i] = input{i, 1, fmt.Sprintf("%s #%d", name, i+1)}
	}
	return inputs
}
