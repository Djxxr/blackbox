package box

import (
	"testing"
	"time"

	"blackbox/internal/events"
	"blackbox/internal/record"
	"blackbox/internal/settings"
)

func opened(t *testing.T) *Box {
	t.Helper()
	directory := t.TempDir()
	choices, err := settings.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	box, err := Open(directory, choices)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(box.samples.Close)
	return box
}

func TestSensorHistoryAndHeat(t *testing.T) {
	box := opened(t)
	to := time.Now().Add(-time.Minute)
	from := to.Add(-10 * time.Minute)
	for at := from; !at.After(to); at = at.Add(10 * time.Second) {
		degrees := float32(50)
		if at.Sub(from) > 5*time.Minute {
			degrees = 97
		}
		if err := box.samples.Append(record.Sample{Time: at.UnixMilli(), CPU: 200}); err != nil {
			t.Fatal(err)
		}
		if err := box.samples.AppendSensors(at.UnixMilli(), []record.Value{{ID: "temperature|cpu|Ryzen|Tctl", Value: degrees}, {ID: "cudzy wpis", Value: 1}}); err != nil {
			t.Fatal(err)
		}
	}
	tracks, err := box.Tracks(from.UnixMilli(), to.UnixMilli())
	if err != nil || len(tracks) != 1 || tracks[0].Min != 50 || tracks[0].Max != 97 || tracks[0].Limit != 95 || *tracks[0].Line[0] != 50 {
		t.Fatalf("%+v %v", tracks, err)
	}
	diagnosis, err := box.Diagnose(from, to)
	if err != nil || len(diagnosis.Issues) != 1 || diagnosis.Issues[0].ID != "heat:cpu" {
		t.Fatalf("%+v %v", diagnosis.Issues, err)
	}
	reading, known := box.before(from, to.Add(time.Second))
	if !known || len(reading.Sensors) != 1 || reading.Sensors[0].Value != 97 {
		t.Errorf("%+v", reading)
	}
}

func TestAlertsAreRareAndObeySettings(t *testing.T) {
	box := opened(t)
	var got []Alert
	box.Notify = func(alert Alert) { got = append(got, alert) }
	now := time.Now()
	old := []events.Event{{Time: now.Add(-48 * time.Hour), Type: events.BlueScreen, Title: "stary"}}
	fresh := append(old, events.Event{Time: now.Add(-time.Hour), Type: events.BlueScreen, Title: "nowy"}, events.Event{Time: now.Add(-time.Minute), Type: events.AppCrash, Title: "crash"})
	box.announce(nil, fresh, now) // the first reading of the log
	box.announce(fresh, fresh, now)
	if len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	box.announce(old, fresh, now)
	if len(got) != 1 || got[0].Title != "nowy" || !got[0].Serious {
		t.Fatalf("%+v", got)
	}
	choices := box.settings.Get()
	box.announce(fresh[:2], fresh, now) // a program crash alone, and only the important ones by default
	choices.Alert = "all"
	box.settings.Set(choices)
	box.announce(fresh[:2], fresh, now)
	choices.Alert = "off"
	box.settings.Set(choices)
	box.announce(old, fresh, now)
	if len(got) != 2 || got[1].Title != "crash" {
		t.Fatalf("%+v", got)
	}
}

func TestSlowdownNeedsMeasurements(t *testing.T) {
	box := opened(t)
	verdict, err := box.Slowdown()
	if err != nil || verdict.State != "unknown" {
		t.Fatalf("%+v %v", verdict, err)
	}
	now := time.Now()
	for i := range 40 {
		box.samples.Append(record.Sample{Time: now.Add(time.Duration(i-40) * 2 * time.Second).UnixMilli(), CPU: 990, GPU: record.NoGPU, Procs: []record.Proc{{Name: "kompilator", CPU: 900}}})
	}
	verdict, err = box.Slowdown()
	if err != nil || verdict.State != "slow" || len(verdict.Culprits) != 1 || verdict.Culprits[0].Name != "kompilator" {
		t.Fatalf("%+v %v", verdict, err)
	}
}
