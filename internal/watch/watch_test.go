package watch

import (
	"path/filepath"
	"testing"
	"time"

	"blackbox/internal/trace"
)

func TestRecordStaysShort(t *testing.T) {
	now, path := time.Now(), filepath.Join(t.TempDir(), "x.json")
	record := Record{Version: "1"}
	record.add(trace.Caught{At: now.AddDate(0, 0, -90), Took: 300})
	for i := range mostKept + 10 {
		record.add(trace.Caught{At: now.Add(time.Duration(i) * time.Minute), Took: 400, Kind: trace.Freeze, With: []string{"driver a.sys"}})
	}
	if len(record.Caught) != mostKept || record.Caught[0].At.Before(now) {
		t.Fatal(len(record.Caught))
	}
	if err := record.save(path); err != nil {
		t.Fatal(err)
	}
	if again, err := load(path); err != nil || len(again.Caught) != mostKept || again.Version != "1" {
		t.Fatal(err, len(again.Caught))
	}
}
