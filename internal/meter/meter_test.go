package meter

import (
	"testing"
	"time"

	"blackbox/internal/record"
)

func TestUsageIsTheDifferenceBetweenReadings(t *testing.T) {
	before := reading{
		busy: 1000, total: 4000, memTotal: 100, gpu: record.NoGPU,
		diskBusy:  map[string]uint64{"a": 100, "b": 0},
		processes: map[processID]process{{1, 1}: {"game", 100, 1 << 30, 0}, {2, 1}: {"stary", 900, 0, 0}},
	}
	after := reading{
		busy: 1750, total: 5000, memUsed: 40, memTotal: 100, netIn: 4096, gpu: record.NoGPU,
		diskBusy: map[string]uint64{"a": 1100, "b": 100, "nowy": 999999},
		processes: map[processID]process{
			{1, 1}: {"game", 500, 1 << 30, 8 << 20},
			{3, 7}: {"game", 100, 1 << 30, 0}, // a second process of the same program
			{2, 9}: {"inny", 50, 0, 0},        // the same number, but already another process
		},
	}
	got := compare(before, after, 2*time.Second)
	if got.CPU != 750 || got.Mem != 400 || got.Disk != 500 || got.NetIn != 2 {
		t.Fatalf("%+v", got)
	}
	if game := got.Procs[0]; game != (record.Proc{Name: "game", CPU: 500, Mem: 2048, Disk: 4096}) {
		t.Fatalf("%+v", game)
	}
	if other := got.Procs[1]; other.Name != "inny" || other.CPU != 50 {
		t.Fatalf("%+v", other)
	}
}

func TestRealSystemCanBeMeasured(t *testing.T) {
	meter := New()
	if _, ready, err := meter.Measure(time.Now()); err != nil || ready {
		t.Fatal(ready, err)
	}
	until := time.Now().Add(700 * time.Millisecond)
	for x := 0; time.Now().Before(until); x++ {
	}
	sample, ready, err := meter.Measure(time.Now())
	if err != nil || !ready {
		t.Fatal(ready, err)
	}
	if sample.CPU == 0 || sample.CPU > 1000 || sample.Mem == 0 || len(sample.Procs) == 0 {
		t.Fatalf("%+v", sample)
	}
	t.Logf("%+v", sample)
}

func BenchmarkRead(b *testing.B) {
	source := newSource()
	for range b.N {
		source.read()
	}
}
