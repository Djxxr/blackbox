package box

import (
	"testing"
	"time"

	"blackbox/internal/frames"
	"blackbox/internal/record"
)

func TestGameIsKeptWithCauses(t *testing.T) {
	box := open(t, t.TempDir())
	start := time.Now().Add(-10 * time.Minute)
	for i := range 150 {
		sample := record.Sample{Time: start.Add(time.Duration(i) * 2 * time.Second).UnixMilli(), Front: "game.exe", CPU: 300, Mem: 400, GPU: 900}
		if i == 50 {
			sample.Disk = 1000
		}
		if i == 100 {
			sample.Procs = []record.Proc{{Name: "game.exe", CPU: 500}, {Name: "MsMpEng.exe", CPU: 220}}
		}
		if err := box.samples.Append(sample); err != nil {
			t.Fatal(err)
		}
	}
	moments := []time.Duration{0}
	for at := time.Duration(0); at < 290*time.Second; {
		length := 10 * time.Millisecond
		for _, bad := range []time.Duration{100 * time.Second, 200 * time.Second, 250 * time.Second} {
			if at <= bad && at+length > bad {
				length = 90 * time.Millisecond
			}
		}
		at += length
		moments = append(moments, at)
	}
	session := frames.Analyze("game.exe", start, moments)
	if err := box.KeepGame(session); err != nil {
		t.Fatal(err)
	}
	other := *session
	other.Game = "beside.exe" // it was drawing, but nobody was looking at it
	box.KeepGame(&other)
	box.KeepGame(session)
	kept := box.GamesPlayed()
	if len(kept) != 1 || kept[0].Many != 3 || kept[0].Stutters[0].Cause != "the disk was working at 100%" || kept[0].Stutters[1].Cause != "MsMpEng was working in the background" || kept[0].Stutters[2].Cause != "" {
		t.Fatalf("%d %+v", len(kept), kept[0].Stutters)
	}
	if box.ForgetGame("game.exe", session.From) != nil || len(box.GamesPlayed()) != 0 || box.ForgetGame("game.exe", session.From) == nil {
		t.Error("deleting a measurement")
	}
}
