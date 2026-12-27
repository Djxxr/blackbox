package probe

import (
	"maps"
	"testing"
)

func asus(id uint16) (*fake, *Probe) {
	hardware := &fake{family: "nuvoton", id: id, base: 0x0290, lock: 0x10, driven: true, registers: map[uint16]byte{0x804f: 0x5c, 0x004f: 0xa3}}
	for index := range nuvotonMode {
		hardware.registers[nuvotonMode[index]], hardware.registers[nuvotonDuty[index]] = 0x43, byte(100+index) // Smart Fan IV, as the BIOS leaves it
	}
	return hardware, New(hardware, Identity{Vendor: "AuthenticAMD", Maker: "ASUSTeK COMPUTER INC.", Board: "PRIME B650-PLUS"})
}

func TestNuvotonChangesOnlyItsFanAndGivesEverythingBack(t *testing.T) {
	for _, id := range []uint16{0xc803, 0xd42b, 0xd451, 0xd802} {
		hardware, probe := asus(id)
		before := maps.Clone(hardware.registers)
		drive, err := probe.Drive()
		if err != nil {
			t.Fatal(err)
		}
		if len(hardware.written) != 0 || !drive.Untested() || len(drive.Outputs()) < 3 {
			t.Error("preparing alone wrote something", hardware.written, drive.Outputs())
		}
		if duty, err := drive.Duty(); err != nil || len(duty) != 0 {
			t.Error("the BIOS is in control, and the program thinks otherwise", duty, err)
		}
		if err := drive.Set(1, 60); err != nil {
			t.Fatal(err)
		}
		if hardware.registers[0x209] != 153 || hardware.registers[0x202] != 0x03 {
			t.Errorf("%#x %#x", hardware.registers[0x209], hardware.registers[0x202])
		}
		for register, value := range hardware.registers {
			if value != before[register] && register != 0x209 && register != 0x202 {
				t.Errorf("someone else's register %#x was touched", register)
			}
		}
		if duty, _ := drive.Duty(); duty[1] != 60 || len(duty) != 1 {
			t.Error(duty)
		}
		drive.Set(0, 100)
		memory := drive.Origin()
		if err := New(hardware, probe.identity).Restore(memory); err != nil { // the way the guard does it
			t.Fatal(err)
		}
		if !maps.Equal(before, hardware.registers) {
			t.Errorf("different after handing back\n%v\n%v", before, hardware.registers)
		}
		if drive.Set(7, 50) == nil || drive.Set(1, 101) == nil {
			t.Error("a bad speed was accepted")
		}
		if len(hardware.strange) != 0 {
			t.Error("someone else's ports were touched", hardware.strange)
		}
	}
}

func TestNuvotonRefusesWhatItDoesNotKnow(t *testing.T) {
	hardware, probe := asus(0xd42b)
	probe.identity.Board = "UNKNOWN BOARD"
	if _, err := probe.Drive(); err == nil {
		t.Error("an unknown layout was accepted")
	}
	hardware, probe = asus(0xd592)
	hardware.family, hardware.page = "paged", pageReleased
	if _, err := probe.Drive(); err == nil {
		t.Error("the other family was accepted")
	}
	hardware, probe = asus(0xd42b)
	drive, _ := probe.Drive()
	hardware.driven = false
	if drive.Set(0, 10) == nil {
		t.Error("the write didn't go in, and the program didn't notice")
	}
	if probe.Restore([]byte(`{"chip":"Nuvoton NCT6797D","base":656}`)) == nil {
		t.Error("the state of another chip was accepted")
	}
}
