package box

import (
	"os"
	"strings"
	"testing"
	"time"

	"blackbox/internal/events"
	"blackbox/internal/inventory"
	"blackbox/internal/record"
	"blackbox/internal/settings"
)

func open(t *testing.T, directory string) *Box {
	t.Helper()
	choices, _ := settings.Open(directory)
	box, err := Open(directory, choices)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(box.samples.Close) // Windows nie usunie otwartego pliku
	return box
}

func put(t *testing.T, box *Box, at time.Time, items ...inventory.Item) {
	t.Helper()
	snapshot := inventory.Snapshot{Time: at, Items: items}
	if err := box.save(snapshot); err != nil {
		t.Fatal(err)
	}
	box.times, box.latest = append(box.times, at), snapshot
}

var (
	day   = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	steam = inventory.Item{Category: inventory.Programs, Key: "steam", Name: "Steam", Value: "1"}
	junk  = inventory.Item{Category: inventory.Autostart, Key: "syf", Name: "Syf", Value: "syf.exe"}
)

func TestAnyTwoDaysCanBeCompared(t *testing.T) {
	directory := t.TempDir()
	box := open(t, directory)
	put(t, box, day, steam)
	put(t, box, day.AddDate(0, 0, 1), steam, junk)
	put(t, box, day.AddDate(0, 0, 2), junk)

	box = open(t, directory) // po ponownym uruchomieniu wszystko musi być to samo
	got, err := box.Compare(day.Add(time.Hour), day.AddDate(0, 0, 1).Add(time.Hour))
	if err != nil || len(got.Changes) != 1 || got.Changes[0].Name != "Syf" {
		t.Fatalf("%+v %v", got, err)
	}
	got, _ = box.Compare(day.AddDate(-1, 0, 0), time.Now())
	if len(got.Changes) != 2 || !got.From.Equal(day) || !got.First.Equal(day) {
		t.Fatalf("%+v", got)
	}
}

func TestDamagedInventoryIsSkipped(t *testing.T) {
	directory := t.TempDir()
	box := open(t, directory)
	put(t, box, day, steam)
	put(t, box, day.AddDate(0, 0, 1), junk)
	os.WriteFile(box.path(day.AddDate(0, 0, 1)), []byte("śmieci"), 0o600)
	if again := open(t, directory); len(again.times) != 1 || again.latest.Items[0] != steam {
		t.Fatalf("%+v", again.latest)
	}
}

func TestUnreadCategoryKeepsItsOldContent(t *testing.T) {
	previous := inventory.Snapshot{Items: []inventory.Item{steam, junk}}
	got := fill(inventory.Snapshot{Items: []inventory.Item{steam}, Failed: []inventory.Category{inventory.Autostart}}, previous)
	if len(got.Failed) != 0 || len(inventory.Diff(previous, got)) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestDiagnosisJoinsEventsWithMeasurements(t *testing.T) {
	box := open(t, t.TempDir())
	at := time.Now().Add(-time.Hour)
	for i := range 60 {
		sample := record.Sample{Time: at.Add(time.Duration(i-60) * 2 * time.Second).UnixMilli(), CPU: 300, Mem: 970, GPU: record.NoGPU, Front: "gra.exe"}
		if err := box.samples.Append(sample); err != nil {
			t.Fatal(err)
		}
	}
	box.events = []events.Event{{Time: at, Kind: events.Crash, Type: events.AppCrash, Title: "Awaria: gra.exe", Program: "gra.exe"}}
	got, err := box.Diagnose(at.AddDate(0, 0, -7), time.Now())
	if err != nil || len(got.Issues) != 2 || got.Recorded != 118_000 { // awaria i prawie pełna pamięć
		t.Fatalf("%+v %v", got, err)
	}
	var crash string
	for _, issue := range got.Issues {
		if issue.ID == "app-crash:gra.exe" {
			crash = strings.Join(issue.Facts, " ") + issue.Causes[0].Text
		}
	}
	if !strings.Contains(crash, "RAM 97%") || !strings.Contains(crash, "Zabrakło RAM-u") {
		t.Fatal(crash)
	}
	if text, found, _ := box.Report("app-crash:gra.exe", at.AddDate(0, 0, -7), time.Now()); !found || !strings.Contains(text, "Crash: gra") {
		t.Fatal(text)
	}
}

func TestTapeShowsGapsAndMarks(t *testing.T) {
	box := open(t, t.TempDir())
	start := day.UnixMilli()
	for i := range 100 {
		if i >= 40 && i < 60 {
			continue // komputer był wyłączony
		}
		sample := record.Sample{Time: start + int64(i)*2000, CPU: 100, Mem: 500, GPU: record.NoGPU, Procs: []record.Proc{{Name: "a", CPU: 90}}}
		if err := box.samples.Append(sample); err != nil {
			t.Fatal(err)
		}
	}
	box.events = []events.Event{{Time: day.Add(time.Minute), Kind: events.Crash, Title: "Awaria: gra"}, {Time: day.Add(time.Hour), Title: "później"}}
	tape, err := box.Tape(start, start+200_000, 10)
	if err != nil {
		t.Fatal(err)
	}
	if tape.Buckets[0].CPU != 100 || tape.Buckets[0].GPU != -1 || tape.Buckets[4] != nil || tape.Buckets[9] == nil {
		t.Fatalf("%+v", tape.Buckets)
	}
	if len(tape.Marks) != 1 || tape.Marks[0].Title != "Awaria: gra" {
		t.Fatalf("%+v", tape.Marks)
	}
	moment, _ := box.Moment(start, start+10_000)
	if moment.Samples != 6 || moment.CPU != 100 || moment.Procs[0].CPU != 90 {
		t.Fatalf("%+v", moment)
	}
}
