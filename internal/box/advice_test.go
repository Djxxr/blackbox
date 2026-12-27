package box

import (
	"testing"
	"time"

	"blackbox/internal/optimize"
	"blackbox/internal/record"
)

func TestEffectNeedsEnoughOnBothSides(t *testing.T) {
	box := opened(t)
	at := time.Now().Add(-time.Hour)
	fill := func(from, to time.Time, mem, lag uint16) {
		for now := from; now.Before(to); now = now.Add(2 * time.Second) {
			if err := box.samples.Append(record.Sample{Time: now.UnixMilli(), Mem: mem, Lag: lag}); err != nil {
				t.Fatal(err)
			}
		}
	}
	fill(at.Add(-time.Hour), at, 600, 2000)
	if _, _, ready, err := box.Effect(at); ready || err != nil {
		t.Error("after a change there is nothing to compare yet", err)
	}
	fill(at.Add(time.Second), at.Add(50*time.Minute), 400, 0)
	before, after, ready, err := box.Effect(at)
	if err != nil || !ready || before.Mem != 600 || after.Mem != 400 || before.Freezes == 0 || after.Freezes != 0 {
		t.Errorf("%+v %+v %v %v", before, after, ready, err)
	}
}

func TestGamesAreGuessedFromRecordings(t *testing.T) {
	box := opened(t)
	start := time.Now().Add(-3 * time.Hour)
	for i := range 600 {
		sample := record.Sample{Time: start.Add(time.Duration(i) * 2 * time.Second).UnixMilli(), Front: "cs2.exe", GPU: 900}
		switch {
		case i >= 500:
			sample.Front, sample.GPU = "notepad.exe", 10
		case i >= 300:
			sample.Front = "chrome.exe"
		}
		box.samples.Append(sample)
	}
	if games, err := box.Games(); err != nil || len(games) != 1 || games[0] != "cs2.exe" {
		t.Error(games, err)
	}
}

func TestOnlyUnusedHeavyStartupIsPointedOut(t *testing.T) {
	items := []optimize.StartupItem{
		{Name: "Launcher", Program: "Launcher.exe", Enabled: true}, {Name: "Discord", Program: "Discord.exe", Enabled: true},
		{Name: "Small", Program: "small.exe", Enabled: true}, {Name: "Off", Program: "off.exe"},
	}
	usage := []Usage{{Name: "launcher.exe", Mem: 400}, {Name: "Discord.exe", Mem: 500, Used: true}, {Name: "small.exe", Mem: 20}, {Name: "off.exe", Mem: 900}}
	if names, memory := idle(items, usage); len(names) != 1 || names[0] != "Launcher" || memory != 400 {
		t.Error(names, memory)
	}
}
