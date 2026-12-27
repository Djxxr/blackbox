package trace

import (
	"encoding/binary"
	"testing"
	"time"

	"blackbox/internal/etw"
)

func TestEventsBecomeNames(t *testing.T) {
	start := time.Now()
	c := newCollector(start)
	d := &decoder{collector: c, clock: etw.Clock{Rate: 10_000_000, Start: start}, disks: map[uint32]string{1: "WDC"}, threads: func(id uint32) string { return map[uint32]string{77: "game.exe"}[id] },
		areas: []area{{0xfffff80000000000, "ntoskrnl.exe"}, {0xfffff80010000000, "nvlddmkm.sys"}}}
	dpc := make([]byte, 16)
	binary.LittleEndian.PutUint64(dpc, 1000)
	binary.LittleEndian.PutUint64(dpc[8:], 0xfffff80010001234)
	d.add(perfInfo, opDPC, 1000+50_000, dpc) // 5 ms
	disk := make([]byte, 52)
	binary.LittleEndian.PutUint32(disk, 1)
	binary.LittleEndian.PutUint64(disk[40:], 6_000_000) // 600 ms
	binary.LittleEndian.PutUint32(disk[48:], 77)
	d.add(diskIO, opDiskRead, 10_000_000, disk)
	d.add(diskIO, opDiskRead, 10_000_000, disk[:20])
	d.add(perfInfo, opDPC, 5, dpc) // end before the beginning
	c.stall(start.Add(500*time.Millisecond), start.Add(900*time.Millisecond))
	report := c.report(start.Add(time.Minute))
	if len(report.Drivers) != 1 || report.Drivers[0].Name != "nvlddmkm.sys" || report.Drivers[0].Longest != 5 || report.Disks[0].Program != "game.exe" || report.Disks[0].Longest != 600 {
		t.Fatalf("%+v", report)
	}
	if with := report.Stalls[0].With; len(with) != 1 || with[0] != "disk WDC (waiting: game.exe)" {
		t.Errorf("%q", with)
	}
	if owner(d.areas, 5) != "unknown driver" {
		t.Error("an address outside the drivers got a name")
	}
}

func TestStallWatcher(t *testing.T) {
	stop := make(chan struct{})
	go func() { time.Sleep(100 * time.Millisecond); close(stop) }()
	watchStalls(time.Minute, stop, func(int) {})
	t.Log(len(drivers()), "drivers")
}
