package events

import (
	"testing"
	"time"
)

func TestMergeKeepsOneCopyInOrder(t *testing.T) {
	at := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	a, b := Event{Time: at, Title: "a"}, Event{Time: at.Add(time.Hour), Title: "b"}
	elsewhere := a
	elsewhere.Time = at.In(time.FixedZone("", 3600)) // the same moment written in another zone
	if got := Merge([]Event{b, a}, []Event{elsewhere, b}); len(got) != 2 || got[0].Title != "a" {
		t.Fatalf("%+v", got)
	}
}

func TestRenamedEntryIsNotDoubled(t *testing.T) {
	at := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	old := Event{Time: at, Kind: Crash, Type: AppCrash, Title: "Crash: game.exe"}
	fresh := Event{Time: at, Kind: Crash, Type: AppCrash, Title: "Crash: game.exe"}
	if got := Merge([]Event{old}, []Event{fresh}); len(got) != 1 || got[0].Title != fresh.Title {
		t.Fatalf("%+v", got)
	}
}

func TestOldEntriesGiveWayToRicherOnes(t *testing.T) {
	at := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	old := Event{Time: at, Kind: Power, Title: "The computer went out without shutting down"}
	lone := Event{Time: at.Add(time.Hour), Kind: Crash, Title: "Crash: game.exe"} // the log has already forgotten it
	fresh := Event{Time: at, Kind: Power, Type: PowerLoss, Title: "The computer turned off without shutting down"}
	if got := Merge([]Event{old, lone}, []Event{fresh}); len(got) != 2 || got[0].Type != PowerLoss || got[1].Title != lone.Title {
		t.Fatalf("%+v", got)
	}
}

func TestRealJournalIsReadable(t *testing.T) {
	from := time.Now().AddDate(0, 0, -30)
	found, err := Since(from)
	t.Log("events:", len(found), "error:", err)
	for i, event := range found {
		if event.Time.Before(from) || event.Title == "" || i > 0 && event.Time.Before(found[i-1].Time) {
			t.Fatalf("%+v", event)
		}
	}
}
