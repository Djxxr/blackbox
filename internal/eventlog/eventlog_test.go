package eventlog

import (
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func TestTheSameEntryIsShownOnce(t *testing.T) {
	entries := []Entry{
		{Time: noon, Level: Warning, Source: "Microsoft-Windows-DistributedCOM", ID: 10016, Message: "old"},
		{Time: noon.Add(time.Hour), Level: Warning, Source: "Microsoft-Windows-DistributedCOM", ID: 10016, Message: "new"},
		{Time: noon, Level: Error, Source: "disk", ID: 7, Message: "bad block"},
		{Time: noon, Level: Error, Source: "Foreign program", ID: 7, Message: "who knows what"},
		{Time: noon, Level: Error, Source: "kernel", Message: "nvme0n1: I/O error, dev nvme0n1, sector 1234"},
		{Time: noon, Level: Error, Source: "kernel", Message: "nvme0n1: I/O error, dev nvme0n1, sector 9999"},
	}
	groups := gather(entries)
	if len(groups) != 4 {
		t.Fatalf("%+v", groups)
	}
	if first := groups[0]; first.Worry != Act {
		t.Errorf("the most important should come first: %+v", first)
	}
	last := groups[3]
	if last.Worry != Ignore || last.Count != 2 || last.Message != "new" || last.First != noon.UnixMilli() || last.Last != noon.Add(time.Hour).UnixMilli() {
		t.Errorf("%+v", last)
	}
	for _, group := range groups {
		if group.Source == "Foreign program" && (group.Worry != Unknown || group.Title != "" || group.Message == "") {
			t.Errorf("an unknown entry should stay in the original: %+v", group)
		}
		if group.Source == "kernel" && group.Count != 2 {
			t.Errorf("the entries differ only by a number: %+v", group)
		}
	}
}

func TestDriverFamilies(t *testing.T) {
	for source, title := range map[string]string{"stornvme": "The disk didn't respond and was reset", "iaStorAC": "The disk didn't respond and was reset"} {
		if known, ok := explain(Entry{Source: source, ID: 129}); !ok || known.title != title {
			t.Errorf("%s: %+v", source, known)
		}
	}
	if known, ok := explain(Entry{Source: "stornvme", ID: 11}); !ok || known.title != "NVMe disk controller error" {
		t.Errorf("%+v", known)
	}
	if _, ok := explain(Entry{Source: "diskmon", ID: 7}); ok {
		t.Error("a similar name isn't the same source")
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
