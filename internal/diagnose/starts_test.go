package diagnose

import (
	"strings"
	"testing"
	"time"

	"blackbox/internal/boots"
)

func TestSlowerStart(t *testing.T) {
	now := time.Date(2026, 12, 27, 20, 0, 0, 0, time.UTC)
	day := func(back int) int64 { return now.AddDate(0, 0, -back).UnixMilli() }
	trend := &boots.Trend{Metric: boots.Whole, Kind: boots.Fast, Since: day(5), Before: 30_000, After: 46_000, Counts: [2]int{8, 3}, Times: []int64{day(5), day(3), day(1)}, Known: day(25),
		Grown: []boots.Grown{{Name: "Teams.exe", Kind: "program", After: 9000, New: true}, {Name: "nvlddmkm", Kind: "driver", Before: 700, After: 3000}}}
	issues := Issues(Evidence{Windows: true, Now: now, Starts: trend, Changes: []Change{{now.AddDate(0, 0, -6), "Startup programs, new entry: Teams", `C:\Teams\Teams.exe`}, {now.AddDate(0, 0, -40), "Old", ""}}})
	if len(issues) != 1 {
		t.Fatalf("%+v", issues)
	}
	one := issues[0]
	if one.ID != "slower-start" || one.Weight != Notable || one.Count != 3 || one.Times[0] != day(1) || !strings.Contains(one.Facts[0], "took 30 s before. Since 22 December it takes 46 s.") {
		t.Errorf("%+v", one)
	}
	if len(one.Causes) != 2 || one.Causes[0].Text != "Teams" || one.Causes[0].Strength != Strong || one.Causes[1].Strength != Possible || !strings.Contains(one.Causes[1].Why, "less than a second") {
		t.Errorf("%+v", one.Causes)
	}
	if one.Onset == nil || one.Onset.Quiet != 20 || len(one.Onset.Suspects) != 1 || one.Onset.Suspects[0].For[0] != "Concerns the same program." {
		t.Errorf("%+v", one.Onset)
	}
	if Issues(Evidence{Now: now}) == nil || len(Issues(Evidence{Now: now})) != 0 {
		t.Error("an issue out of nothing")
	}
}
