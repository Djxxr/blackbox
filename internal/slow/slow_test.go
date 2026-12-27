package slow

import (
	"testing"

	"blackbox/internal/record"
)

func find(samples ...record.Sample) []Episode {
	var finder Finder
	for i, sample := range samples {
		if sample.Time == 0 {
			sample.Time = int64(i) * 2000
		}
		finder.Add(sample)
	}
	return finder.Episodes()
}

func repeat(sample record.Sample, times int) []record.Sample {
	samples := make([]record.Sample, times)
	for i := range samples {
		samples[i] = sample
	}
	return samples
}

var (
	idle     = record.Sample{CPU: 50, Mem: 400}
	diskBusy = record.Sample{CPU: 200, Mem: 400, Disk: 1000, Front: "game.exe", Procs: []record.Proc{
		{Name: "game.exe", CPU: 150, Mem: 5000, Disk: 100}, {Name: "steam.exe", CPU: 20, Mem: 300, Disk: 80_000},
	}}
)

func TestEpisodeNamesTheRealCulprit(t *testing.T) {
	samples := append(append(repeat(idle, 10), repeat(diskBusy, 20)...), repeat(idle, 10)...)
	got := find(samples...)
	want := Episode{From: 20_000, To: 58_000, Reason: Disk, Culprit: "steam.exe", Share: 80_000, Front: "game.exe"}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("%+v", got)
	}
}

func TestShortPeaksAreNormal(t *testing.T) {
	if got := find(append(repeat(idle, 5), append(repeat(diskBusy, 3), repeat(idle, 9)...)...)...); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestOneLongFreezeCounts(t *testing.T) {
	frozen := idle
	frozen.Lag = 4000
	if got := find(append(repeat(idle, 5), frozen)...); len(got) != 1 || got[0].Reason != Lag {
		t.Fatalf("%+v", got)
	}
}

func TestSleepSplitsEpisodes(t *testing.T) {
	samples := repeat(diskBusy, 20)
	for i := range samples {
		samples[i].Time = int64(i+1) * 2000
		if i >= 10 {
			samples[i].Time += 3_600_000
		}
	}
	if got := find(samples...); len(got) != 2 {
		t.Fatalf("%+v", got)
	}
}
