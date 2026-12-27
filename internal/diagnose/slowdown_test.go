package diagnose

import (
	"encoding/json"
	"strings"
	"testing"

	"blackbox/internal/events"
	"blackbox/internal/record"
	"blackbox/internal/sensors"
)

func calm() Load {
	return Load{Samples: 60, CPU: 100, Mem: 400, Disk: 20, GPU: 30, Front: "gra.exe", Procs: []record.Proc{
		{Name: "gra.exe", CPU: 60, Mem: 6000, Disk: 100}, {Name: "chrome.exe", CPU: 30, Mem: 9000, Disk: 5000},
	}}
}

var week = Usual{Known: true, CPU: 90, Mem: 420, Disk: 10, Procs: map[string]record.Proc{
	"gra.exe": {Name: "gra.exe", CPU: 50, Mem: 5800}, "chrome.exe": {Name: "chrome.exe", CPU: 20, Mem: 2000, Disk: 40},
}}

func TestTheBottleneckIsNamed(t *testing.T) {
	for name, one := range map[string]struct {
		change func(*Load)
		state  State
		title  string
	}{
		"quiet":     {func(*Load) {}, Fine, "Nothing is holding"},
		"RAM":       {func(l *Load) { l.Mem = 950 }, Slow, "RAM"},
		"disk":      {func(l *Load) { l.Disk = 990 }, Slow, "disk"},
		"CPU":       {func(l *Load) { l.CPU = 960 }, Slow, "CPU"},
		"GPU":       {func(l *Load) { l.GPU = 990 }, Busy, "GPU"},
		"delay":     {func(l *Load) { l.Lag = 1400 }, Slow, "stutters"},
		"too early": {func(l *Load) { l.Samples = 2 }, Unmeasured, "Not enough"},
	} {
		load := calm()
		one.change(&load)
		got := load.Explain(week, nil, 0.5, 16)
		if got.State != one.state || !strings.Contains(got.Title, one.title) {
			t.Errorf("%s: %s %s", name, got.State, got.Title)
		}
		if content, _ := json.Marshal(got); strings.Contains(string(content), "null") {
			t.Errorf("%s: %s", name, content)
		}
	}
}

func TestUnusualUseIsAStrongHint(t *testing.T) {
	load := calm()
	load.Mem = 950
	got := load.Explain(week, nil, 0.5, 16)
	if len(got.Culprits) == 0 || got.Culprits[0].Name != "chrome.exe" || got.Causes[0].Strength != Strong || !strings.Contains(got.Causes[0].Why, "8.8 GB") {
		t.Errorf("%+v", got)
	}
	load.Procs = load.Procs[:1] // the game takes as much as always
	if got = load.Explain(week, nil, 0.5, 16); got.Causes[0].Strength != Possible {
		t.Errorf("%+v", got.Causes)
	}
}

func TestOneBusyThreadIsVisible(t *testing.T) {
	load := calm()
	got := load.Explain(week, nil, 0.05, 16) // 6% of 16 threads is one thread
	if got.State != Fine || len(got.Causes) != 2 || !strings.Contains(got.Causes[0].Text, "one CPU thread") || !strings.Contains(got.Causes[1].Text, "Low space") {
		t.Errorf("%+v", got.Causes)
	}
}

func TestHeatIsABottleneck(t *testing.T) {
	load := calm()
	load.CPU = 700
	got := load.Explain(week, []sensors.Reading{{Kind: sensors.Temperature, Part: sensors.CPU, Name: "Tctl", Value: 96}}, 0.5, 16)
	if got.State != Slow || !strings.Contains(got.Title, "Temperature") {
		t.Errorf("%+v", got)
	}
}

func TestSensorsBeforeAShutdown(t *testing.T) {
	reading := Reading{Last: evening, GPU: -1, CPU: 300, Sensors: []sensors.Reading{
		{Kind: sensors.Voltage, Part: sensors.Board, Name: "+12V", Value: 11.02},
		{Kind: sensors.Temperature, Part: sensors.CPU, Name: "Tctl", Value: 97},
	}}
	issue := only(t, Evidence{Windows: true, Events: []events.Event{powerLossAt(evening)}, Before: measured(reading)})
	facts := strings.Join(issue.Facts, " ")
	if !strings.Contains(facts, "+12V rail 11.02 V") || !strings.Contains(facts, "97.0°C") {
		t.Error(facts)
	}
	if strengthOf(issue, "Power supply") != Possible || strengthOf(issue, "CPU overheating") != Possible {
		t.Errorf("%+v", issue.Causes)
	}
	reading.Sensors = []sensors.Reading{{Kind: sensors.Voltage, Part: sensors.Board, Name: "+12V", Value: 12.1}}
	issue = only(t, Evidence{Windows: true, Events: []events.Event{powerLossAt(evening)}, Before: measured(reading)})
	for _, cause := range issue.Causes {
		if cause.Text == "Power supply" {
			t.Error("poprawne napięcie nie jest poszlaką")
		}
	}
}

func TestHeatBecomesAnIssue(t *testing.T) {
	from := evening.UnixMilli()
	issue := only(t, Evidence{Heat: []sensors.Hot{{From: from, To: from + 90_000, Part: sensors.CPU, Device: "Ryzen", Peak: 97}}})
	if issue.ID != "heat:cpu" || issue.Part != CPU || issue.Unknown == "" || len(issue.Steps) == 0 || len(issue.Records) != 1 {
		t.Errorf("%+v", issue)
	}
}
