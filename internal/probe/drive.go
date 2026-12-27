package probe

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Fan control registers in ITE chips. Described after LibreHardwareMonitor and the it87 driver from Linux.
const (
	iteMain     = 0x13 // bits 0-2: whether the first three outputs control the speed or only switch on
	iteSoftware = 0x7f // a cleared highest bit means software control
	iteByItself = 0x80
	iteOutputs  = 5
)

var (
	iteControl = [iteOutputs]byte{0x15, 0x16, 0x17, 0x7f, 0xa7}
	iteDuty    = [iteOutputs]byte{0x63, 0x6b, 0x73, 0x7b, 0xa3}
	// Only these chips: their control registers are the same and well described.
	iteDriven = map[string]bool{"ITE IT8686E": true, "ITE IT8688E": true, "ITE IT8689E": true}
)

// Output is an output that can be controlled.
type Output struct {
	Index int
	Name  string
}

// Origin is the state of the registers from before the first change. It is enough to hand control back to the BIOS.
type Origin struct {
	Chip    string           `json:"chip"`
	Base    uint16           `json:"base"`
	Main    byte             `json:"main"`
	Control [iteOutputs]byte `json:"control"`
	Duty    [iteOutputs]byte `json:"duty"`
}

// driven is a chip whose fan control registers are known.
type driven interface {
	count() int
	remember() ([]byte, error) // the state before the first change
	set(index int, percent float64, origin []byte) error
	duty(index int) (percent float64, ours bool, err error)
	giveBack(origin []byte) error
}

// Drive controls the fans of one board that was recognized for sure.
type Drive struct {
	hardware Hardware
	chip     driven
	origin   []byte
	outputs  []Output
	untested bool
}

// Untested says that the registers are well known, but nobody has confirmed control on a board like this with Blackbox yet.
func (d *Drive) Untested() bool { return d.untested }

var (
	ErrUnknownBoard = errors.New("on this board Blackbox only reads the fans. It controls them only where it knows the chip and the header layout")
	errBusy         = errors.New("another monitoring program is using the bus")
	errChip         = errors.New("the sensor chip isn't responding")
)

// controlled returns the chip if Blackbox knows how to control fans on it.
func (p *Probe) controlled() (chip driven, untested bool) {
	switch found := p.chip.(type) {
	case *ite:
		if iteDriven[found.model.name] && strings.HasPrefix(p.identity.Maker, "Gigabyte") {
			return found, false
		}
	case *nuvoton:
		return found, true
	}
	return nil, false
}

// Drive prepares control and remembers the initial state. It writes nothing yet.
func (p *Probe) Drive() (*Drive, error) {
	layout, known := boards()[strings.ToUpper(p.identity.Board)]
	if !known {
		return nil, ErrUnknownBoard
	}
	var drive *Drive
	err := errBusy
	p.hardware.Exclusive(ISA, func() {
		if p.chip == nil {
			p.chip = p.find()
		}
		chip, untested := p.controlled()
		if chip == nil {
			err = ErrUnknownBoard
			return
		}
		drive = &Drive{hardware: p.hardware, chip: chip, untested: untested}
		if drive.origin, err = chip.remember(); err != nil {
			return
		}
		for _, turns := range layout.turns {
			if turns.index < chip.count() {
				drive.outputs = append(drive.outputs, Output{turns.index, turns.name})
			}
		}
		if len(drive.outputs) == 0 { // the table knows this board, but not what is plugged in where
			err = ErrUnknownBoard
		}
	})
	if err != nil {
		return nil, err
	}
	return drive, nil
}

func (i *ite) count() int { return iteOutputs }

func (i *ite) remember() ([]byte, error) {
	origin, err := i.origin()
	if err != nil {
		return nil, err
	}
	return json.Marshal(origin)
}

func (i *ite) origin() (Origin, error) {
	origin := Origin{Chip: i.model.name, Base: i.base}
	if _, ok := i.read(); !ok {
		return origin, errChip
	}
	var ok bool
	if origin.Main, ok = i.get(iteMain); !ok {
		return origin, errChip
	}
	for n := range iteOutputs {
		var first, second bool
		origin.Control[n], first = i.get(iteControl[n])
		origin.Duty[n], second = i.get(iteDuty[n])
		if !first || !second {
			return origin, errChip
		}
	}
	return origin, nil
}

// put writes a register and checks right away that the write went in.
func (i *ite) put(register, value byte) error {
	if err := i.hardware.Out(i.base+indexPort, register); err != nil {
		return err
	}
	if err := i.hardware.Out(i.base+dataPort, value); err != nil {
		return err
	}
	if now, ok := i.get(register); !ok || now != value {
		return fmt.Errorf("the chip didn't accept a write to register %#x", register)
	}
	return nil
}

func (d *Drive) Outputs() []Output { return d.outputs }

func (d *Drive) Origin() []byte { return d.origin }

func (d *Drive) exclusive(do func() error) error {
	err := errBusy
	if !d.hardware.Exclusive(ISA, func() { err = do() }) {
		return errBusy
	}
	return err
}

// Set sets the speed of one output, 0-100%.
func (d *Drive) Set(index int, percent float64) error {
	if index < 0 || index >= d.chip.count() || !(percent >= 0 && percent <= 100) {
		return errors.New("invalid speed")
	}
	return d.exclusive(func() error { return d.chip.set(index, percent, d.origin) })
}

func (i *ite) set(index int, percent float64, before []byte) error {
	var origin Origin
	if err := json.Unmarshal(before, &origin); err != nil {
		return err
	}
	// First the value, then the switch. In the opposite order the fan would get a random speed for a moment.
	if err := i.put(iteDuty[index], byte(percent*255/100+0.5)); err != nil {
		return err
	}
	if index < 3 {
		main, ok := i.get(iteMain)
		if !ok {
			return errChip
		}
		if main&(1<<index) == 0 {
			if err := i.put(iteMain, main|1<<index); err != nil {
				return err
			}
		}
	}
	if control, ok := i.get(iteControl[index]); !ok {
		return errChip
	} else if control&iteByItself == 0 && (control == iteSoftware || i.model.name != "ITE IT8689E") {
		return nil
	}
	value := byte(iteSoftware)
	if i.model.name != "ITE IT8689E" {
		value = origin.Control[index] &^ iteByItself
	}
	return i.put(iteControl[index], value)
}

func (i *ite) duty(index int) (float64, bool, error) {
	control, first := i.get(iteControl[index])
	value, second := i.get(iteDuty[index])
	if !first || !second {
		return 0, false, errChip
	}
	return float64(value) * 100 / 255, control&iteByItself == 0, nil
}

// Duty reads the speeds of outputs under software control.
func (d *Drive) Duty() (map[int]float64, error) {
	duty := map[int]float64{}
	err := d.exclusive(func() error {
		for _, output := range d.outputs {
			percent, ours, err := d.chip.duty(output.Index)
			if err != nil {
				return err
			}
			if ours {
				duty[output.Index] = percent
			}
		}
		return nil
	})
	return duty, err
}

// Release restores the state from before the first change.
func (d *Drive) Release() error {
	return d.exclusive(func() error { return d.chip.giveBack(d.origin) })
}

var errOtherBoard = errors.New("the saved state comes from another board")

func (i *ite) giveBack(before []byte) error {
	var origin Origin
	if err := json.Unmarshal(before, &origin); err != nil {
		return err
	}
	if origin.Chip != i.model.name || origin.Base != i.base {
		return errOtherBoard
	}
	var errs []error
	for n := range iteOutputs {
		errs = append(errs, i.put(iteDuty[n], origin.Duty[n]), i.put(iteControl[n], origin.Control[n]))
	}
	main, ok := i.get(iteMain)
	if !ok {
		return errChip
	}
	return errors.Join(append(errs, i.put(iteMain, main&^7|origin.Main&7))...)
}

// Restore runs in the guard: it has only the record of the state and its own connection to the driver.
func (p *Probe) Restore(origin []byte) error {
	err := errBusy
	p.hardware.Exclusive(ISA, func() {
		if p.chip == nil {
			p.chip = p.find()
		}
		if chip, _ := p.controlled(); chip != nil {
			err = chip.giveBack(origin)
		} else {
			err = errChip
		}
	})
	return err
}
