package probe

import (
	"maps"
	"testing"
	"time"
)

func gigabyte(id uint16) (*fake, *Probe) {
	hardware := &fake{family: "ite", id: id, base: 0x0a40, driven: true, registers: map[uint16]byte{
		0x58: 0x90, 0x00: 0x11, 0x0c: 1 << 4, iteMain: 0x70, 0x15: 0x82, 0x16: 0x81, 0x17: 0x80, 0x7f: 0x80, 0xa7: 0x83, 0x63: 90, 0x6b: 80, 0x73: 70, 0x7b: 60, 0xa3: 255,
	}}
	return hardware, New(hardware, Identity{Vendor: "AuthenticAMD", Maker: "Gigabyte Technology Co., Ltd.", Board: "B550 AORUS ELITE V2"})
}

func TestDriveChangesOnlyItsFanAndGivesEverythingBack(t *testing.T) {
	for _, id := range []uint16{0x8686, 0x8688, 0x8689} {
		hardware, probe := gigabyte(id)
		before := maps.Clone(hardware.registers)
		drive, err := probe.Drive()
		if err != nil {
			t.Fatal(err)
		}
		if len(hardware.written) != 0 {
			t.Error("preparing alone wrote something", hardware.written)
		}
		if outputs := drive.Outputs(); len(outputs) != 5 || outputs[0].Name != "CPU Fan" || outputs[4].Name != "CPU Optional Fan" {
			t.Errorf("%+v", outputs)
		}
		if duty, err := drive.Duty(); err != nil || len(duty) != 0 {
			t.Error("a speed set by the BIOS isn't known, and the program gave one", duty, err)
		}
		if err := drive.Set(1, 40); err != nil {
			t.Fatal(err)
		}
		if hardware.registers[0x6b] != 102 || hardware.registers[0x16]&0x80 != 0 || hardware.registers[iteMain] != 0x72 {
			t.Errorf("%#x %#x %#x", hardware.registers[0x6b], hardware.registers[0x16], hardware.registers[iteMain])
		}
		for register, value := range hardware.registers {
			if value != before[register] && register != 0x6b && register != 0x16 && register != iteMain {
				t.Errorf("someone else's register %#x was touched", register)
			}
		}
		if duty, _ := drive.Duty(); duty[1] != 40 {
			t.Error(duty)
		}
		drive.Set(0, 100)
		drive.Set(4, 71)
		if err := drive.Release(); err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(before, hardware.registers) {
			t.Errorf("different after handing back\n%v\n%v", before, hardware.registers)
		}
		if drive.Set(5, 50) == nil || drive.Set(-1, 50) == nil || drive.Set(1, 101) == nil {
			t.Error("a bad speed was accepted")
		}
		if len(hardware.strange) != 0 {
			t.Error("someone else's ports were touched", hardware.strange)
		}
	}
}

// The guard doesn't know the service's Drive, it has only the record of the state and its own connection.
func TestGuardRestoresFromMemory(t *testing.T) {
	hardware, probe := gigabyte(0x8689)
	before := maps.Clone(hardware.registers)
	drive, _ := probe.Drive()
	memory := drive.Origin()
	for index := range 5 {
		drive.Set(index, 33)
	}
	other := New(hardware, probe.identity)
	if err := other.Restore(memory); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(before, hardware.registers) {
		t.Error("the guard didn't restore the state")
	}
	if other.Restore([]byte(`{"chip":"ITE IT8688E","base":2624}`)) == nil {
		t.Error("the state of another chip was accepted")
	}
}

func TestDriveRefusesWhatItDoesNotKnow(t *testing.T) {
	for name, spoil := range map[string]func(*fake, *Probe){
		"another manufacturer": func(_ *fake, p *Probe) { p.identity.Maker = "ASUSTeK" },
		"unknown board":        func(_ *fake, p *Probe) { p.identity.Board = "B999 NEW" },
		"another chip":         func(f *fake, _ *Probe) { f.id = 0x8728 },
		"silence":              func(f *fake, _ *Probe) { f.registers[0x58] = 0 },
	} {
		hardware, probe := gigabyte(0x8689)
		spoil(hardware, probe)
		if _, err := probe.Drive(); err == nil {
			t.Error(name)
		}
		if len(hardware.written) != 0 {
			t.Error(name, "something was written")
		}
	}
	hardware, probe := gigabyte(0x8689)
	drive, _ := probe.Drive()
	hardware.driven = false // a chip that ignores writes
	if drive.Set(0, 10) == nil {
		t.Error("the write didn't go in, and the program didn't notice")
	}
	probe.Read(time.Now())
}
