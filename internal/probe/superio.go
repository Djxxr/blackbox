package probe

import (
	"errors"
	"strings"
)

// chip is a recognized sensor chip. False from read means that the chip stopped answering sensibly.
type chip interface {
	name() string
	read() (raw, bool)
	usual() layout // inputs that mean the same on every board
}

const (
	deviceSelect  = 0x07
	chipID        = 0x20
	baseAddress   = 0x60
	nuvotonDevice = 0x0b
	iteDevice     = 0x04
	lockRegister  = 0x28
	lockBit       = 0x10
)

// config is the configuration registers of the chip, available only between entering and leaving.
type config struct {
	hardware Hardware
	port     uint16
	err      error
}

func (c *config) out(port uint16, value byte) {
	if c.err == nil {
		c.err = c.hardware.Out(port, value)
	}
}

func (c *config) get(register byte) byte {
	c.out(c.port, register)
	value, err := c.hardware.In(c.port + 1)
	c.err = errors.Join(c.err, err)
	return value
}

func (c *config) set(register, value byte) {
	c.out(c.port, register)
	c.out(c.port+1, value)
}

func (c *config) word(register byte) uint16 {
	return uint16(c.get(register))<<8 | uint16(c.get(register+1))
}

// base returns the address of the sensors, read twice, because a wrong address would lead to someone else's ports.
func (c *config) base(device byte) (uint16, bool) {
	c.set(deviceSelect, device)
	first, second := c.word(baseAddress), c.word(baseAddress)
	return first, c.err == nil && first == second && first >= 0x100 && first&0xf007 == 0
}

func (p *Probe) find() chip {
	for slot, port := range []uint16{0x2e, 0x4e} {
		// The second ITE chip on Gigabyte boards may hang from the search itself.
		if slot == 1 && strings.HasPrefix(p.identity.Maker, "Gigabyte") {
			break
		}
		if p.hardware.Slot(slot) != nil {
			return nil
		}
		if found := p.findNuvoton(port); found != nil {
			return found
		}
		if slot == 0 {
			if found := p.findITE(port); found != nil {
				return found
			}
		}
	}
	return nil
}

func (p *Probe) findNuvoton(port uint16) chip {
	c := config{hardware: p.hardware, port: port}
	c.out(port, 0x87)
	c.out(port, 0x87)
	defer func() { p.hardware.Out(port, 0xaa) }()
	id := c.word(chipID)
	model, known := nuvotons[id]
	if !known && id>>4 == 0xc56 {
		model, known = nuvotonModel{name: "Nuvoton NCT6779D", fans: 5}, true
	}
	if c.err != nil || !known || p.hardware.Allow() != nil {
		return nil
	}
	base, ok := c.base(nuvotonDevice)
	if !ok {
		return nil
	}
	if model.locks {
		if options := c.get(lockRegister); c.err == nil && options&lockBit != 0 {
			c.set(lockRegister, options&^lockBit)
		}
	}
	if model.paged {
		return &pagedNuvoton{p.hardware, base, model}
	}
	return &nuvoton{p.hardware, base, model}
}

func (p *Probe) findITE(port uint16) chip {
	c := config{hardware: p.hardware, port: port}
	for _, value := range []byte{0x87, 0x01, 0x55, 0x55} {
		c.out(port, value)
	}
	defer func() {
		p.hardware.Out(port, 0x02)
		p.hardware.Out(port+1, 0x02)
	}()
	model, known := ites[c.word(chipID)]
	if c.err != nil || !known || p.hardware.Allow() != nil {
		return nil
	}
	base, ok := c.base(iteDevice)
	if !ok {
		return nil
	}
	return &ite{p.hardware, base, model}
}
