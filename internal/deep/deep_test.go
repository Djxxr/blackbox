package deep

import (
	"encoding/binary"
	"testing"
	"time"
	"unicode/utf16"
)

// fakeDump builds a dump laid out as Windows writes it, with the given size of an entry in the driver list.
func fakeDump(code uint32, params [4]uint64, entrySize int, names []string) []byte {
	const list, text = 0x3000, 0x20000
	data := make([]byte, 0x30000)
	copy(data, dumpSignature)
	put32 := func(at int, value uint32) { binary.LittleEndian.PutUint32(data[at:], value) }
	put64 := func(at int, value uint64) { binary.LittleEndian.PutUint64(data[at:], value) }
	put32(atCode, code)
	for i, value := range params {
		put64(atParams+8*i, value)
	}
	put64(atTime, uint64(time.Date(2026, 12, 25, 18, 55, 0, 0, time.UTC).Unix()*10_000_000+filetimeToUnix))
	put32(triageDrivers, list)
	put32(triageCount, uint32(len(names)))
	at := text
	for i, name := range names {
		entry := list + i*entrySize
		put32(entry, uint32(at))
		put64(entry+moduleBase, 0xfffff80000000000+uint64(i)*0x1000000)
		put32(entry+moduleSize, 0x200000)
		wide := utf16.Encode([]rune(name))
		put32(at, uint32(len(wide)))
		for j, unit := range wide {
			binary.LittleEndian.PutUint16(data[at+4+2*j:], unit)
		}
		at += 4 + 2*len(wide) + 2
		at += at % 2
	}
	return data
}

func TestDumpPointsAtTheDriverHoldingTheFaultAddress(t *testing.T) {
	names := []string{`\SystemRoot\system32\ntoskrnl.exe`, "hal.dll", "vmaudio.sys", "nvlddmkm.sys"}
	for _, size := range []int{0x90, 0xa8, 0xb8} {
		dump, err := parseDump("a.dmp", fakeDump(0x3b, [4]uint64{0xc0000005, 0xfffff80002001234}, size, names))
		if err != nil || dump.Module != "vmaudio.sys" || dump.Kernel || dump.Code != "0x3b" || dump.Time.UTC().Hour() != 18 {
			t.Fatalf("%x: %+v %v", size, dump, err)
		}
	}
	if dump, _ := parseDump("a.dmp", fakeDump(0x3b, [4]uint64{0, 0xfffff80000001234}, 0xa8, names)); dump.Module != "ntoskrnl.exe" || !dump.Kernel {
		t.Fatalf("%+v", dump)
	}
}

func TestDumpWithoutTrustworthyListNamesNobody(t *testing.T) {
	names := []string{"ntoskrnl.exe", "a.sys", "b.sys"}
	broken := fakeDump(0x3b, [4]uint64{0, 0xfffff80001000010}, 0xa8, names)
	binary.LittleEndian.PutUint64(broken[0x3000+0xa8+moduleBase:], 0x1234) // a second entry without a sensible address
	if dump, err := parseDump("a.dmp", broken); err != nil || dump.Module != "" {
		t.Fatalf("%+v %v", dump, err)
	}
	if dump, _ := parseDump("a.dmp", fakeDump(0x133, [4]uint64{1, 0xfffff80001000010}, 0xa8, names)); dump.Module != "" {
		t.Fatal("this code gives no address of the error")
	}
	for _, junk := range [][]byte{nil, []byte("PAGEDU64"), make([]byte, atTriage)} {
		if _, err := parseDump("a.dmp", junk); err == nil {
			t.Fatal("garbage was accepted")
		}
	}
}

func FuzzDumpNeverPanics(f *testing.F) {
	f.Add(fakeDump(0x3b, [4]uint64{0, 0xfffff80001000010}, 0xa8, []string{"a.sys"})[:0x3200])
	f.Fuzz(func(t *testing.T, data []byte) { parseDump("a.dmp", data) })
}

func TestBootsAreJoinedWithWhatSlowedThem(t *testing.T) {
	const event = `<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><EventID>`
	boots := parseBoots([]byte(event + `100</EventID><TimeCreated SystemTime='2026-12-25T18:56:30Z'/></System><EventData><Data Name='BootTime'>48210</Data></EventData></Event>
` + event + `101</EventID><TimeCreated SystemTime='2026-12-25T18:56:30Z'/></System><EventData><Data Name='Name'>Discord.exe</Data><Data Name='FriendlyName'>Discord</Data><Data Name='TotalTime'>6100</Data></EventData></Event>
` + event + `103</EventID><TimeCreated SystemTime='2026-12-20T10:00:00Z'/></System><EventData><Data Name='Name'>X</Data><Data Name='TotalTime'>9000</Data></EventData></Event>`))
	if len(boots) != 1 || boots[0].Total != 48210 || len(boots[0].Slow) != 1 || boots[0].Slow[0].Name != "Discord" {
		t.Fatalf("%+v", boots)
	}
}

func TestSystemdTimesAreRead(t *testing.T) {
	boot, ok := parseSystemd("Startup finished in 8.1s (firmware) + 2.0s (loader) + 1min 2.500s (userspace) = 1min 12.600s \ngraphical.target reached", " 1min 1.050s docker.service\n       812ms NetworkManager.service\n        20ms tmp.mount\n", time.Now())
	if !ok || boot.Total != 72600 || len(boot.Slow) != 2 || boot.Slow[0].Took != 61050 {
		t.Fatalf("%+v", boot)
	}
}

func TestWorryingDisk(t *testing.T) {
	number := func(n int64) *int64 { return &n }
	for _, test := range []struct {
		disk Disk
		want bool
	}{
		{Disk{Healthy: true}, false},
		{Disk{Healthy: true, Wear: number(12), Errors: number(0)}, false},
		{Disk{Healthy: true, Wear: number(94)}, true},
		{Disk{Healthy: true, Errors: number(3)}, true},
		{Disk{}, true},
	} {
		if test.disk.Worrying() != test.want {
			t.Errorf("%+v", test.disk)
		}
	}
}
