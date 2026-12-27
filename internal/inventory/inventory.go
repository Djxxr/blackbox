// Package inventory lists what is in the system and compares two such lists.
package inventory

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"blackbox/internal/language"
	"blackbox/internal/problem"
)

type Category string

const (
	Programs  Category = "programs"
	Autostart Category = "autostart"
	Services  Category = "services"
	Tasks     Category = "tasks"
	Drivers   Category = "drivers"
	System    Category = "system"
	Ports     Category = "ports"
	Settings  Category = "settings"
	Hardware  Category = "hardware"
)

// Categories in the order in which they are worth reading when something broke.
var Categories = []struct {
	ID    Category `json:"id"`
	Title string   `json:"title"`
}{
	{Programs, "Programs"},
	{Drivers, "Drivers"},
	{System, "System and updates"},
	{Autostart, "Autostart"},
	{Services, "Services"},
	{Tasks, "Task Scheduler"},
	{Ports, "Open ports"},
	{Settings, "Settings"},
	{Hardware, "Hardware"},
}

// Item is one thing in the system. Its identity comes from the category and key, and Value reveals a change.
type Item struct {
	Category Category `json:"category"`
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Value    string   `json:"value"`          // a version, a command or a state
	Note     string   `json:"note,omitempty"` // an explanation whose change means nothing
}

type Snapshot struct {
	Time  time.Time `json:"time"`
	Form  int       `json:"form,omitempty"` // 0 is the time when the sources were in Polish
	Items []Item    `json:"items"`
	// Failed is the categories that couldn't be read. Comparing skips them,
	// because otherwise a momentary error would look like removing everything.
	Failed []Category `json:"failed,omitempty"`
}

// Change describes a difference: no Before is something new, no After is something removed.
type Change struct {
	Category Category `json:"category"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // added, removed albo changed
	Before   string   `json:"before,omitempty"`
	After    string   `json:"after,omitempty"`
	Note     string   `json:"note,omitempty"`
}

// collector reads one category.
type collector struct {
	category Category
	collect  func() ([]Item, error)
}

func Take() Snapshot {
	snapshot := Snapshot{Time: time.Now(), Form: Form}
	for _, source := range collectors {
		items, err := source.collect()
		if err != nil {
			problem.Log("snapshot "+string(source.category), err)
			snapshot.Failed = append(snapshot.Failed, source.category)
			continue
		}
		for _, item := range items {
			item.Category = source.category
			item.Name = cmp.Or(item.Name, item.Key)
			snapshot.Items = append(snapshot.Items, item)
		}
	}
	snapshot.Items = tidy(snapshot.Items)
	return snapshot
}

// tidy sorts the list and removes repeats that the system gives in several places.
func tidy(items []Item) []Item {
	slices.SortStableFunc(items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(a.Category, b.Category), cmp.Compare(a.Key, b.Key), cmp.Compare(a.Value, b.Value))
	})
	return slices.CompactFunc(items, func(a, b Item) bool { return a.Category == b.Category && a.Key == b.Key })
}

func Diff(before, after Snapshot) []Change {
	type identity struct {
		category Category
		key      string
	}
	skipped := map[Category]bool{}
	for _, category := range slices.Concat(before.Failed, after.Failed) {
		skipped[category] = true
	}
	old := make(map[identity]Item, len(before.Items))
	for _, item := range before.Items {
		old[identity{item.Category, item.Key}] = item
	}
	changes := []Change{}
	for _, item := range after.Items {
		id := identity{item.Category, item.Key}
		previous, known := old[id]
		delete(old, id)
		change := Change{Category: item.Category, Name: item.Name, After: item.Value, Note: item.Note}
		switch {
		case skipped[item.Category] || known && previous.Value == item.Value:
			continue
		case known:
			change.Kind, change.Before = "changed", previous.Value
		default:
			change.Kind = "added"
		}
		changes = append(changes, change)
	}
	for _, item := range old {
		if !skipped[item.Category] {
			changes = append(changes, Change{
				Category: item.Category, Name: item.Name, Kind: "removed", Before: item.Value, Note: item.Note,
			})
		}
	}
	order := map[Category]int{}
	for i, category := range Categories {
		order[category.ID] = i
	}
	slices.SortFunc(changes, func(a, b Change) int {
		return cmp.Or(
			cmp.Compare(order[a.Category], order[b.Category]),
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.Before+a.After, b.Before+b.After),
		)
	})
	return changes
}

// Form is the current way of writing snapshots.
const Form = 1

var (
	oldKeys = strings.NewReplacer("komputer, 32 bity", "computer, 32-bit", "komputer", "computer", "użytkownika", "user's", "użytkownik", "user", "systemowa", "system",
		"sklep", "store", "usluga", "service", "urzadzenie", "device", "tymczasowy", "temporary")
	oldWords = strings.NewReplacer(" tymczasowy", " temporary", "Aktualizacja KB", "Update: KB", "Dysk ", "Disk ", "Serwer DNS ", "DNS server ",
		", kompilacja ", ", build ", "PATH, komputer", "PATH, computer", "PATH, użytkownik", "PATH, user",
		"usługa systemowa", "service system", "usługa użytkownika", "service user's")
	oldStates = [][2]string{
		{"wyłączony: ", "turned off: "}, {"wyłączone: ", "turned off: "}, {"turned off: wbudowana czynność Windowsa", "turned off: built-in Windows action"},
		{"wbudowana czynność Windowsa", "built-in Windows action"}, {"treść ", "content "}, {"zainstalowana", "installed"},
		{"przy starcie systemu", "at system start"}, {"automatycznie", "automatically"}, {"na żądanie", "on demand"},
		{"wyłączona", "turned off"}, {"wyłączony", "off"}, {"włączony", "on"},
	}
)

// Modern turns an old snapshot into today's form, so that a change of words in Blackbox doesn't look like a change in the system.
func (s *Snapshot) Modern() {
	if s.Form >= Form {
		return
	}
	s.Form = Form
	names := map[Category]Category{
		"programy": Programs, "uslugi": Services, "zadania": Tasks, "sterowniki": Drivers, "porty": Ports, "ustawienia": Settings, "sprzet": Hardware,
	}
	for i := range s.Items {
		item := &s.Items[i]
		if name, ok := names[item.Category]; ok {
			item.Category = name
		}
		parts := strings.SplitN(item.Key, ":", 3)
		for j := range parts[:len(parts)-1] {
			if j == 0 || parts[0] == "path" || item.Category == Ports {
				parts[j] = oldKeys.Replace(parts[j])
			}
		}
		item.Key = strings.Join(parts, ":")
		item.Name = oldWords.Replace(language.Original(item.Name))
		item.Note = oldWords.Replace(language.Original(item.Note))
		// The value is often a command, so only the words Blackbox put in front of it change.
		for _, word := range oldStates {
			if rest, ok := strings.CutPrefix(item.Value, word[0]); ok {
				item.Value = word[1] + rest
			}
		}
		if item.Category == System {
			item.Value = oldWords.Replace(item.Value)
		}
	}
	for i, category := range s.Failed {
		if name, ok := names[category]; ok {
			s.Failed[i] = name
		}
	}
}
