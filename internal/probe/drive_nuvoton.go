package probe

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Fan control registers of the NCT6779D and NCT679x family. The nct6775 driver from Linux and LibreHardwareMonitor give the same ones.
// The NCT668x family, common on MSI boards, works in a completely different way and stays read-only.
var (
	nuvotonMode = [...]uint16{0x102, 0x202, 0x302, 0x802, 0x902, 0xa02, 0xb02} // the higher half: 0 is software control
	nuvotonDuty = [...]uint16{0x109, 0x209, 0x309, 0x809, 0x909, 0xa09, 0xb09}
)

const nuvotonByItself = 0xf0

// nuvotonOrigin is the state of the registers from before the first change.
type nuvotonOrigin struct {
	Chip string `json:"chip"`
	Base uint16 `json:"base"`
	Mode []byte `json:"mode"`
	Duty []byte `json:"duty"`
}

func (n *nuvoton) count() int { return min(n.model.fans, len(nuvotonMode)) }

func (n *nuvoton) remember() ([]byte, error) {
	origin := nuvotonOrigin{Chip: n.model.name, Base: n.base}
	if _, ok := n.read(); !ok {
		return nil, errChip
	}
	for index := range n.count() {
		mode, first := n.get(nuvotonMode[index])
		duty, second := n.get(nuvotonDuty[index])
		if !first || !second {
			return nil, errChip
		}
		origin.Mode, origin.Duty = append(origin.Mode, mode), append(origin.Duty, duty)
	}
	return json.Marshal(origin)
}

func (n *nuvoton) write(address uint16, value byte) error {
	for _, one := range [][2]byte{{indexPort, 0x4e}, {dataPort, byte(address >> 8)}, {indexPort, byte(address)}, {dataPort, value}} {
		if err := n.hardware.Out(n.base+uint16(one[0]), one[1]); err != nil {
			return err
		}
	}
	return nil
}

// put writes a register and checks right away that the write went in.
func (n *nuvoton) put(address uint16, value byte) error {
	if err := n.write(address, value); err != nil {
		return err
	}
	if now, ok := n.get(address); !ok || now != value {
		return fmt.Errorf("the chip didn't accept a write to register %#x", address)
	}
	return nil
}

func (n *nuvoton) set(index int, percent float64, _ []byte) error {
	value := byte(percent*255/100 + 0.5)
	mode, ok := n.get(nuvotonMode[index])
	if !ok {
		return errChip
	}
	if mode&nuvotonByItself != 0 {
		// The value goes in before the switch, so that the fan doesn't get a random speed for a moment. While the chip is in control
		// it may ignore this write, so it is checked only afterwards.
		if err := n.write(nuvotonDuty[index], value); err != nil {
			return err
		}
		if err := n.put(nuvotonMode[index], mode&^nuvotonByItself); err != nil {
			return err
		}
	}
	return n.put(nuvotonDuty[index], value)
}

func (n *nuvoton) duty(index int) (float64, bool, error) {
	mode, first := n.get(nuvotonMode[index])
	value, second := n.get(nuvotonDuty[index])
	if !first || !second {
		return 0, false, errChip
	}
	return float64(value) * 100 / 255, mode&nuvotonByItself == 0, nil
}

func (n *nuvoton) giveBack(before []byte) error {
	var origin nuvotonOrigin
	if err := json.Unmarshal(before, &origin); err != nil {
		return err
	}
	if origin.Chip != n.model.name || origin.Base != n.base || len(origin.Mode) != n.count() || len(origin.Duty) != n.count() {
		return errOtherBoard
	}
	var errs []error
	for index := range n.count() {
		// First the speed, while the program still has control, then the switch back to the chip.
		errs = append(errs, n.write(nuvotonDuty[index], origin.Duty[index]), n.put(nuvotonMode[index], origin.Mode[index]))
	}
	return errors.Join(errs...)
}
