// Package disks reads the state of disks, remembers it and says what is getting worse.
package disks

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

type Health struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Size     int64  `json:"size"`
	Critical uint8  `json:"critical"`
	Failing  bool   `json:"failing"`

	Temperature *int     `json:"temperature"`
	Wear        *int     `json:"wear"`
	Spare       *int     `json:"spare"`
	SpareLeast  *int     `json:"spareLeast"`
	Hours       *int64   `json:"hours"`
	Written     *float64 `json:"written"`
	Read        *float64 `json:"read"`
	Errors      *int64   `json:"errors"`
	Unsafe      *int64   `json:"unsafe"`
	Moved       *int64   `json:"moved"`
	Cable       *int64   `json:"cable"`
	Pending     *int64   `json:"pending"`

	Reason string `json:"reason,omitempty"`
}

func (h Health) Known() bool {
	return h.Failing || h.Wear != nil || h.Hours != nil || h.Errors != nil || h.Moved != nil || h.Pending != nil
}

type Record struct {
	At time.Time `json:"at"`
	Health
}

type Tone string

const (
	Bad   Tone = "bad"
	Watch Tone = "watch"
)

type Note struct {
	Tone Tone   `json:"tone"`
	Text string `json:"text"`
}

type View struct {
	Record
	History []Record `json:"history"`
	Notes   []Note   `json:"notes"`
	Outlook string   `json:"outlook"`
}

const (
	historyFile = "disks.json"
	keepRecords = 800
	recordEvery = 12 * time.Hour
	newLook     = 30 * 24 * time.Hour
	outlookFrom = 14 * 24 * time.Hour
)

type Book struct {
	mutex   sync.Mutex
	path    string
	records map[string][]Record
	latest  []Record
	read    time.Time
	failure string
}

func Open(directory string) *Book {
	book := &Book{path: filepath.Join(directory, historyFile), records: map[string][]Record{}}
	if content, err := os.ReadFile(book.path); err == nil && json.Unmarshal(content, &book.records) != nil {
		book.records = map[string][]Record{}
	}
	for key, list := range book.records {
		if list = slices.DeleteFunc(list, func(one Record) bool { return !one.Known() }); len(list) > 0 {
			book.records[key] = list
		} else {
			delete(book.records, key)
		}
	}
	return book
}

func (b *Book) Refresh() []Note {
	disks, err := Read()
	b.mutex.Lock()
	b.failure = ""
	if err != nil {
		b.failure = err.Error()
	}
	b.mutex.Unlock()
	return b.Add(disks, time.Now())
}

func (b *Book) Add(disks []Health, now time.Time) []Note {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	fresh := []Note{}
	changed := false
	for _, disk := range disks {
		list := b.records[disk.key()]
		b.show(Record{now, disk}, list)
		if !disk.Known() {
			continue
		}
		before := judge(list)
		if len(list) == 0 || now.Sub(list[len(list)-1].At) >= recordEvery || worse(list[len(list)-1].Health, disk) {
			list = append(list, Record{now, disk})
			list = list[max(0, len(list)-keepRecords):]
			b.records[disk.key()], changed = list, true
			for _, note := range judge(list) {
				if !slices.Contains(before, note) && note.Tone == Bad {
					fresh = append(fresh, Note{note.Tone, disk.Name + ": " + note.Text})
				}
			}
		}
	}
	if len(disks) > 0 {
		b.read = now
	}
	if changed {
		b.save()
	}
	return fresh
}

func (b *Book) show(now Record, list []Record) {
	at := slices.IndexFunc(b.latest, func(one Record) bool { return one.key() == now.key() })
	if at < 0 {
		b.latest = append(b.latest, now)
		at = len(b.latest) - 1
		if !now.Known() && len(list) > 0 {
			b.latest[at] = list[len(list)-1]
		}
		return
	}
	switch before := b.latest[at]; {
	case now.Known():
		b.latest[at] = now
	case !before.Known() && now.Reason != "":
		b.latest[at].Reason = now.Reason
	}
}

func (b *Book) save() {
	content, err := json.Marshal(b.records)
	if err == nil && os.WriteFile(b.path+".new", content, 0o600) == nil {
		os.Rename(b.path+".new", b.path)
	}
}

func (h Health) key() string { return h.Name + "|" + fmt.Sprint(h.Size) }

func grown(before, after *int64) int64 {
	if before == nil || after == nil {
		return 0
	}
	return *after - *before
}

func worse(before, after Health) bool {
	return before.Critical != after.Critical || before.Failing != after.Failing || grown(before.Errors, after.Errors) > 0 || grown(before.Moved, after.Moved) > 0 || grown(before.Pending, after.Pending) > 0
}

func judge(list []Record) []Note {
	notes := []Note{}
	if len(list) == 0 {
		return notes
	}
	now := list[len(list)-1]
	add := func(tone Tone, format string, values ...any) {
		notes = append(notes, Note{tone, fmt.Sprintf(format, values...)})
	}
	if now.Failing {
		add(Bad, "the disk itself reports that it is failing. Back up your data before you do anything else")
	}
	for bit, text := range []string{"the spare blocks are running out", "the safe temperature was exceeded", "reliability has dropped because of errors", "the disk has switched to read-only mode", "the cache protection against power loss doesn't work"} {
		if now.Critical&(1<<bit) != 0 {
			tone := Bad
			if bit == 1 {
				tone = Watch
			}
			add(tone, "%s", text)
		}
	}
	if now.Spare != nil && now.SpareLeast != nil && *now.Spare <= *now.SpareLeast && now.Critical&1 == 0 {
		add(Bad, "%d%% of the spare blocks are left", *now.Spare)
	}
	if now.Wear != nil && *now.Wear >= 90 {
		add(Watch, "wear has reached %d%%. A disk usually keeps working beyond that, but the write warranty is running out", *now.Wear)
	}
	old := list[0]
	for _, record := range list {
		if old = record; now.At.Sub(record.At) <= newLook {
			break
		}
	}
	if more := grown(old.Errors, now.Errors); more > 0 {
		add(Bad, "since %s, %d new data errors", old.At.Format("2 January"), more)
	} else if now.Errors != nil && *now.Errors > 0 {
		add(Watch, "there are %d old data errors, but none have been added recently", *now.Errors)
	}
	if more := grown(old.Moved, now.Moved); more > 0 {
		add(Bad, "since %s, the disk has reallocated %d newly damaged sectors", old.At.Format("2 January"), more)
	} else if now.Moved != nil && *now.Moved > 0 {
		add(Watch, "%d damaged sectors reallocated earlier, no recent change", *now.Moved)
	}
	if more := grown(old.Cable, now.Cable); more > 0 {
		add(Watch, "since %s, %d new transfer errors. The SATA cable is usually to blame, not the disk", old.At.Format("2 January"), more)
	}
	if now.Pending != nil && *now.Pending > 0 {
		add(Bad, "%d sectors can't be read", *now.Pending)
	}
	return notes
}

func outlook(list []Record) string {
	if len(list) < 2 {
		return ""
	}
	first, last := list[0], list[len(list)-1]
	if first.Wear == nil || last.Wear == nil || last.At.Sub(first.At) < outlookFrom || *last.Wear >= 100 {
		return ""
	}
	years := last.At.Sub(first.At).Hours() / 24 / 365
	pace := float64(*last.Wear-*first.Wear) / years
	if pace <= 0 {
		return "Wear hasn't gone up by even one percent in that time."
	}
	left := float64(100-*last.Wear) / pace
	if left > 20 {
		return "At this rate of writing it will last more than 20 years."
	}
	return fmt.Sprintf("At this rate of writing the rated endurance will run out in about %.0f years.", max(1, left))
}

func (b *Book) Views() ([]View, time.Time, string) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	views := []View{}
	for _, disk := range b.latest {
		list := b.records[disk.key()]
		view := View{Record: disk, History: append([]Record{}, list...), Outlook: outlook(list)}
		view.Notes = judge(append(slices.Clone(list), view.Record))
		views = append(views, view)
	}
	slices.SortFunc(views, func(a, b View) int { return cmp.Or(cmp.Compare(b.Size, a.Size), cmp.Compare(a.Name, b.Name)) })
	return views, b.read, b.failure
}

var errNoAccess = errors.New("this disk shows SMART only to an administrator. The button in Hardware, Disks reads it")
