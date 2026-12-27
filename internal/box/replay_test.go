package box

import (
	"testing"
	"time"

	"blackbox/internal/events"
	"blackbox/internal/record"
)

func recorded(t *testing.T, box *Box, from, to time.Time, load uint16) {
	t.Helper()
	for at := from; !at.After(to); at = at.Add(2 * time.Second) {
		if err := box.samples.Append(record.Sample{Time: at.UnixMilli(), CPU: load, Mem: 500, GPU: record.NoGPU, Front: "game.exe"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReplayEndsWhereTheRecordingBrokeOff(t *testing.T) {
	box := open(t, t.TempDir())
	last := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	boot := last.Add(20 * time.Minute)
	recorded(t, box, last.Add(-10*time.Minute), last, 900)
	recorded(t, box, boot.Add(5*time.Second), boot.Add(5*time.Minute), 100) // the work after the next start mustn't get in
	box.events = []events.Event{
		{Time: last.Add(-time.Hour), Kind: events.Boot, Type: events.Started},
		{Time: boot, Kind: events.Boot, Type: events.Started},
		{Time: boot.Add(10 * time.Second), Kind: events.Power, Type: events.PowerLoss, Title: "Sudden power-off"},
	}
	at := boot.Add(10 * time.Second).UnixMilli()
	got, err := box.Replay(at, at, time.Minute)
	if err != nil || !got.Stopped || got.To != last.UnixMilli() || got.At != got.To || len(got.Steps) != 31 || got.Steps[0].CPU != 900 {
		t.Fatalf("%v stopped=%v to=%v at=%v steps=%d", err, got.Stopped, got.To-last.UnixMilli(), got.At-got.To, len(got.Steps))
	}
}

func TestReplayOfACrashShowsWhatHappenedNext(t *testing.T) {
	box := open(t, t.TempDir())
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	recorded(t, box, at.Add(-30*time.Minute), at.Add(-20*time.Minute), 100) // then Blackbox was off
	recorded(t, box, at.Add(-30*time.Second), at.Add(time.Minute), 700)
	box.events = []events.Event{{Time: at, Kind: events.Crash, Type: events.AppCrash, Title: "Crash: game.exe"}}
	got, err := box.Replay(at.UnixMilli(), at.UnixMilli(), 10*time.Minute)
	if err != nil || got.Stopped || got.At != at.UnixMilli() || got.To != at.Add(10*time.Second).UnixMilli() || got.Steps[0].CPU != 700 {
		t.Fatalf("%v %+v", err, got)
	}
	// Nothing was recorded near this one, so there is nothing to show either.
	early := at.Add(-10 * time.Minute).UnixMilli()
	if got, err = box.Replay(early, early, 10*time.Minute); err != nil || len(got.Steps) != 0 {
		t.Fatalf("%v %d", err, len(got.Steps))
	}
}
