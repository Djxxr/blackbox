package disks

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func number(value int64) *int64 { return &value }
func whole(value int) *int      { return &value }

func TestNVMePage(t *testing.T) {
	page := make([]byte, 512)
	page[0] = 0x02
	binary.LittleEndian.PutUint16(page[1:], 273+41)
	page[3], page[4], page[5] = 98, 10, 7
	binary.LittleEndian.PutUint64(page[48:], 20_000_000)
	binary.LittleEndian.PutUint64(page[128:], 12345)
	binary.LittleEndian.PutUint64(page[160:], 3)
	var disk Health
	parseHealth(page, &disk)
	if *disk.Temperature != 41 || *disk.Wear != 7 || *disk.Hours != 12345 || *disk.Errors != 3 || *disk.Written < 10.2 || *disk.Written > 10.3 || disk.Critical != 2 {
		t.Errorf("%+v", disk)
	}
	parseHealth(nil, &disk)
}

func TestSmartTable(t *testing.T) {
	values, limits := make([]byte, 512), make([]byte, 512)
	put := func(i int, id, flags, value byte, raw ...byte) {
		row := values[2+i*12:]
		row[0], row[1], row[3] = id, flags, value
		copy(row[5:], raw)
	}
	put(0, 5, 1, 100, 4)
	put(1, 9, 0, 90, 0x10, 0x27, 0, 0, 0xff, 0xff) // garbage in the higher bytes
	put(2, 194, 0, 60, 36, 0, 20, 0, 50)
	put(3, 197, 0, 100, 2)
	put(4, 202, 0, 88)
	put(5, 199, 0, 100, 9)
	limits[2], limits[3] = 5, 10
	disk := Health{Kind: "SSD"}
	parseSmart(values, limits, &disk)
	if *disk.Moved != 4 || *disk.Hours != 10000 || *disk.Temperature != 36 || *disk.Pending != 2 || *disk.Wear != 12 || *disk.Cable != 9 || disk.Failing {
		t.Errorf("%+v", disk)
	}
	limits[3] = 100
	hard := Health{Kind: "HDD"}
	if parseSmart(values, limits, &hard); !hard.Failing || hard.Wear != nil {
		t.Errorf("%+v", hard)
	}
}

func TestHistoryWarnsAboutChangeOnce(t *testing.T) {
	directory := t.TempDir()
	book := Open(directory)
	start := time.Now().Add(-40 * 24 * time.Hour)
	disk := Health{Name: "Disk", Size: 1, Moved: number(2), Errors: number(0), Wear: whole(10)}
	if notes := book.Add([]Health{disk}, start); len(notes) != 0 {
		t.Error("old sectors aren't a new failure", notes)
	}
	for day := range 38 {
		book.Add([]Health{disk}, start.Add(time.Duration(day)*24*time.Hour))
	}
	disk.Moved, disk.Wear = number(9), whole(12)
	notes := book.Add([]Health{disk}, start.Add(39*24*time.Hour))
	if len(notes) != 1 || notes[0].Tone != Bad || !strings.Contains(notes[0].Text, "7 newly") {
		t.Fatal(notes)
	}
	if again := book.Add([]Health{disk}, start.Add(39*24*time.Hour+time.Minute)); len(again) != 0 {
		t.Error("the same warning a second time", again)
	}
	views, _, _ := Open(directory).Views()
	if len(views) != 0 {
		t.Error("there is no reading yet right after the start")
	}
	views, _, _ = book.Views()
	if len(views) != 1 || len(views[0].Notes) != 1 || !strings.Contains(views[0].Outlook, "about 5 years") {
		t.Errorf("%+v", views[0].Outlook)
	}
}

// An ordinary reading can't see SATA disks and mustn't hide what the administrator read.
func TestEmptyReadingHidesNothing(t *testing.T) {
	directory := t.TempDir()
	book := Open(directory)
	silent := Health{Name: "WDC", Size: 1, Kind: "HDD"}
	full := silent
	full.Hours, full.Moved = number(100), number(0)
	now := time.Now().Add(-time.Hour)
	book.Add([]Health{silent}, now)
	if views, _, _ := book.Views(); len(views) != 1 || views[0].Known() || len(views[0].History) != 0 {
		t.Fatalf("%+v", views)
	}
	book.Add([]Health{full}, now.Add(time.Minute))
	book.Add([]Health{silent}, now.Add(24*time.Hour))
	if views, _, _ := book.Views(); !views[0].Known() || *views[0].Hours != 100 || !views[0].At.Equal(now.Add(time.Minute)) {
		t.Fatalf("an empty reading hid a real one: %+v", views[0])
	}
	again := Open(directory)
	again.Add([]Health{silent}, now.Add(25*time.Hour))
	if views, _, _ := again.Views(); !views[0].Known() || len(views[0].History) != 1 {
		t.Fatalf("the reading disappeared after a restart: %+v", views[0])
	}
}

func TestReadHere(t *testing.T) {
	disks, err := Read()
	t.Logf("%+v %v", disks, err)
}

func TestSpeedCleansUpAfterItself(t *testing.T) {
	directory := t.TempDir()
	var speed Speed
	path := filepath.Join(directory, testName)
	if err := speed.run(t.Context(), path, 16<<20, 150*time.Millisecond); err != nil {
		t.Skip("this file system can't do direct writes: ", err)
	}
	results := speed.State().Results
	if len(results) != 4 {
		t.Fatalf("%+v", results)
	}
	for _, result := range results {
		if result.MB <= 0 {
			t.Errorf("%+v", result)
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the test file was left on the disk")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if speed.run(ctx, path, 16<<20, time.Second) == nil {
		t.Error("an interrupted measurement pretends to be finished")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file was left after stopping")
	}
}
