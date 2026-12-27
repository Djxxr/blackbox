package eventlog

import (
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func TestTheSameEntryIsShownOnce(t *testing.T) {
	entries := []Entry{
		{Time: noon, Level: Warning, Source: "Microsoft-Windows-DistributedCOM", ID: 10016, Message: "stary"},
		{Time: noon.Add(time.Hour), Level: Warning, Source: "Microsoft-Windows-DistributedCOM", ID: 10016, Message: "nowy"},
		{Time: noon, Level: Error, Source: "disk", ID: 7, Message: "bad block"},
		{Time: noon, Level: Error, Source: "Cudzy program", ID: 7, Message: "nie wiadomo co"},
		{Time: noon, Level: Error, Source: "kernel", Message: "nvme0n1: I/O error, dev nvme0n1, sector 1234"},
		{Time: noon, Level: Error, Source: "kernel", Message: "nvme0n1: I/O error, dev nvme0n1, sector 9999"},
	}
	groups := gather(entries)
	if len(groups) != 4 {
		t.Fatalf("%+v", groups)
	}
	if first := groups[0]; first.Worry != Act {
		t.Errorf("najważniejsze ma być pierwsze: %+v", first)
	}
	last := groups[3]
	if last.Worry != Ignore || last.Count != 2 || last.Message != "nowy" || last.First != noon.UnixMilli() || last.Last != noon.Add(time.Hour).UnixMilli() {
		t.Errorf("%+v", last)
	}
	for _, group := range groups {
		if group.Source == "Cudzy program" && (group.Worry != Unknown || group.Title != "" || group.Message == "") {
			t.Errorf("nieznany wpis ma zostać w oryginale: %+v", group)
		}
		if group.Source == "kernel" && group.Count != 2 {
			t.Errorf("wpisy różnią się tylko liczbą: %+v", group)
		}
	}
}

func TestDriverFamilies(t *testing.T) {
	for source, title := range map[string]string{"stornvme": "Dysk nie odpowiedział i został zresetowany", "iaStorAC": "Dysk nie odpowiedział i został zresetowany"} {
		if known, ok := explain(Entry{Source: source, ID: 129}); !ok || known.title != title {
			t.Errorf("%s: %+v", source, known)
		}
	}
	if known, ok := explain(Entry{Source: "stornvme", ID: 11}); !ok || known.title != "Błąd kontrolera dysku NVMe" {
		t.Errorf("%+v", known)
	}
	if _, ok := explain(Entry{Source: "diskmon", ID: 7}); ok {
		t.Error("podobna nazwa to nie to samo źródło")
	}
}

func TestEveryDescriptionIsComplete(t *testing.T) {
	check := func(name string, k known) {
		if k.title == "" || k.meaning == "" || k.worry == "" || k.worry == Unknown || k.worry == Act && k.step == "" {
			t.Errorf("%s: %+v", name, k)
		}
	}
	for _, entry := range numberedEntries {
		check(entry.source, entry.known)
	}
	for _, entry := range phrasedEntries {
		check(entry.pattern.String(), entry.known)
	}
}

func TestReadingTheRealLog(t *testing.T) {
	groups, cut, err := Read(time.Now().Add(-24 * time.Hour))
	t.Log(len(groups), cut, err)
}
