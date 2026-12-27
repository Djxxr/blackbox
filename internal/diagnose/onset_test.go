package diagnose

import (
	"strings"
	"testing"
	"time"

	"blackbox/internal/deep"
)

func at(day, hour int) time.Time {
	return time.Date(2026, 11, 1, hour, 0, 0, 0, time.UTC).AddDate(0, 0, day)
}

func TestOnsetWeighsBothSides(t *testing.T) {
	known, now := at(0, 0), at(40, 0)
	times := []time.Time{at(20, 18), at(22, 18), at(25, 18), at(30, 18)}
	driver := Change{at(20, 10), "New version of the driver", "NVIDIA GeForce 9144"}
	result := onset(times, known, []Change{driver}, GPU, "", now)
	if result == nil || result.Quiet != 20 || result.After != 4 || result.Days != 19 || len(result.Suspects) != 1 || result.Suspects[0].Strength != Strong || len(result.Suspects[0].For) != 3 {
		t.Fatalf("%+v", result)
	}

	// The same, but with arguments against: the driver had changed before, and something else was added that day.
	changes := []Change{{at(5, 10), "New version of the driver", "NVIDIA GeForce 8180"}, driver, {at(20, 12), "Installed", "Discord"}, {at(27, 10), "New version of the driver", "NVIDIA GeForce 9200"}}
	result = onset(times, known, changes, GPU, "", now)
	if len(result.Suspects) != 2 || result.Suspects[0].Strength == Strong || len(result.Suspects[0].Against) != 3 || result.Suspects[1].Strength != Weak {
		t.Errorf("%+v", result.Suspects)
	}
	if !strings.Contains(result.Suspects[0].Title, "9144") {
		t.Error(result.Suspects[0].Title)
	}
	if program := onset(times, known, changes, System, "Discord.exe", now); !strings.Contains(program.Suspects[0].Title, "Discord") {
		t.Errorf("%+v", program.Suspects)
	}
}

func TestOnsetStaysSilentWithoutQuiet(t *testing.T) {
	now := at(40, 0)
	for name, times := range map[string][]time.Time{
		"all the time":      {at(1, 0), at(5, 0), at(9, 0), at(14, 0), at(20, 0)},
		"once, short quiet": {at(8, 0)},
		"none":              nil,
	} {
		if result := onset(times, at(0, 0), nil, GPU, "", now); result != nil {
			t.Errorf("%s: %+v", name, result)
		}
	}
	if onset([]time.Time{at(30, 0)}, time.Time{}, nil, GPU, "", now) != nil {
		t.Error("it isn't known since when there is data")
	}
	if result := onset([]time.Time{at(30, 0)}, at(0, 0), nil, GPU, "", now); result == nil || !strings.Contains(result.Note, "hardware") {
		t.Errorf("%+v", result)
	}
}

func TestDumpsAreCompared(t *testing.T) {
	report := &deep.Report{Dumps: []deep.Dump{
		{Code: "0x3b", Module: "ntoskrnl.exe", Kernel: true, Stack: []string{"vgk.sys", "nvlddmkm.sys"}},
		{Code: "0xd1", Module: "rt640x64.sys", Stack: []string{"rt640x64.sys", "vgk.sys"}},
		{Code: "0x3b", Module: "ntoskrnl.exe", Kernel: true, Stack: []string{"vgk.sys"}},
	}}
	if result := Compare(report); !strings.Contains(result.Title, "vgk.sys keeps coming up on the stack: 3 of 3") || len(result.Lines) != 2 {
		t.Errorf("%+v", result)
	}
	report.Dumps[0].Module, report.Dumps[0].Kernel = "RT640x64.sys", false
	if result := Compare(report); !strings.Contains(result.Title, "rt640x64.sys keeps coming up: 2 of 3") {
		t.Errorf("%+v", result)
	}
	if Compare(nil) != nil || Compare(&deep.Report{}) != nil {
		t.Error("no comparison without minidumps")
	}
}
