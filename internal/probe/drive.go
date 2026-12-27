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

// Drive controls the fans of one board that was recognized for sure.
type Drive struct {
	chip    *ite
	origin  Origin
	outputs []Output
}

var (
	ErrUnknownBoard = errors.New("on this board Blackbox only reads the fans. It controls them only where it knows the chip and the header layout")
	errBusy         = errors.New("another monitoring program is using the bus")
	errChip         = errors.New("the sensor chip isn't responding")
)

// Drive prepares control and remembers the initial state. It writes nothing yet.
func (p *Probe) Drive() (*Drive, error) {
	layout, known := boards()[strings.ToUpper(p.identity.Board)]
	if !known || !strings.HasPrefix(p.identity.Maker, "Gigabyte") {
		return nil, ErrUnknownBoard
	}
	var drive *Drive
	err := errBusy
	p.hardware.Exclusive(ISA, func() {
		if p.chip == nil {
			p.chip = p.find()
		}
		chip, ok := p.chip.(*ite)
		if !ok || !iteDriven[chip.model.name] {
			err = ErrUnknownBoard
			return
		}
		drive = &Drive{chip: chip}
		if drive.origin, err = chip.origin(); err != nil {
			return
		}
		for _, turns := range layout.turns {
			if turns.index < iteOutputs {
				drive.outputs = append(drive.outputs, Output{turns.index, turns.name})
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return drive, nil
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

func (d *Drive) Origin() []byte {
	content, _ := json.Marshal(d.origin)
	return content
}

func (d *Drive) exclusive(do func() error) error {
	err := errBusy
	if !d.chip.hardware.Exclusive(ISA, func() { err = do() }) {
		return errBusy
	}
	return err
}

// Set sets the speed of one output, 0-100%.
func (d *Drive) Set(index int, percent float64) error {
	if index < 0 || index >= iteOutputs || !(percent >= 0 && percent <= 100) {
		return errors.New("invalid speed")
	}
	return d.exclusive(func() error {
		// First the value, then the switch. In the opposite order the fan would get a random speed for a moment.
		if err := d.chip.put(iteDuty[index], byte(percent*255/100+0.5)); err != nil {
			return err
		}
		if index < 3 {
			main, ok := d.chip.get(iteMain)
			if !ok {
				return errChip
			}
			if main&(1<<index) == 0 {
				if err := d.chip.put(iteMain, main|1<<index); err != nil {
					return err
				}
			}
		}
		if control, ok := d.chip.get(iteControl[index]); !ok {
			return errChip
		} else if control&iteByItself == 0 && (control == iteSoftware || d.chip.model.name != "ITE IT8689E") {
			return nil
		}
		value := byte(iteSoftware)
		if d.chip.model.name != "ITE IT8689E" {
			value = d.origin.Control[index] &^ iteByItself
		}
		return d.chip.put(iteControl[index], value)
	})
}

// Duty reads the speeds of outputs under software control.
func (d *Drive) Duty() (map[int]float64, error) {
	duty := map[int]float64{}
	err := d.exclusive(func() error {
		for _, output := range d.outputs {
			control, first := d.chip.get(iteControl[output.Index])
			value, second := d.chip.get(iteDuty[output.Index])
			if !first || !second {
				return errChip
			}
			if control&iteByItself == 0 {
				duty[output.Index] = float64(value) * 100 / 255
			}
		}
		return nil
	})
	return duty, err
}

// Release restores the state from before the first change.
func (d *Drive) Release() error {
	return d.exclusive(func() error { return d.chip.restore(d.origin) })
}

func (i *ite) restore(origin Origin) error {
	if origin.Chip != i.model.name || origin.Base != i.base {
		return errors.New("the saved state comes from another board")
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
	var state Origin
	if err := json.Unmarshal(origin, &state); err != nil {
		return err
	}
	err := errBusy
	p.hardware.Exclusive(ISA, func() {
		if p.chip == nil {
			p.chip = p.find()
		}
		if chip, ok := p.chip.(*ite); ok {
			err = chip.restore(state)
		} else {
			err = errChip
		}
	})
	return err
}
