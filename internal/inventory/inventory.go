// Package inventory robi spis tego, co jest w systemie, i porównuje dwa spisy.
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

// Categories w kolejności, w jakiej warto je czytać, gdy coś się zepsuło.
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

// Item to jedna rzecz w systemie. Tożsamość daje kategoria i klucz, a zmianę wykrywa Value.
type Item struct {
	Category Category `json:"category"`
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Value    string   `json:"value"`          // wersja, polecenie albo stan
	Note     string   `json:"note,omitempty"` // wyjaśnienie, którego zmiana nic nie znaczy
}

type Snapshot struct {
	Time  time.Time `json:"time"`
	Form  int       `json:"form,omitempty"` // 0 is the time when the sources were in Polish
	Items []Item    `json:"items"`
	// Failed to kategorie, których nie udało się odczytać. Porównanie je pomija,
	// bo inaczej chwilowy błąd wyglądałby jak usunięcie wszystkiego.
	Failed []Category `json:"failed,omitempty"`
}

// Change opisuje różnicę: brak Before to nowość, a brak After to usunięcie.
type Change struct {
	Category Category `json:"category"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // added, removed albo changed
	Before   string   `json:"before,omitempty"`
	After    string   `json:"after,omitempty"`
	Note     string   `json:"note,omitempty"`
}

// collector odczytuje jedną kategorię.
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

// tidy układa spis i usuwa powtórki, które system podaje w kilku miejscach.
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

// Modern turns an old snapshot into today's form, so that a change of words in Blackbox doesn't look like a change in the system.
func (s *Snapshot) Modern() {
	if s.Form >= Form {
		return
	}
	s.Form = Form
	names := map[Category]Category{
		"programy": Programs, "uslugi": Services, "zadania": Tasks, "sterowniki": Drivers, "porty": Ports, "ustawienia": Settings, "sprzet": Hardware,
	}
	keys := map[string]string{"sklep": "store", "usluga": "service", "urzadzenie": "device"}
	states := strings.NewReplacer("wyłączony: ", "turned off: ", "wyłączone: ", "turned off: ", ", kompilacja ", ", build ", "Aktualizacja ", "Update: ", "Dysk ", "Disk ", "Serwer DNS ", "DNS server ", "wydanie ", "release ")
	for i := range s.Items {
		item := &s.Items[i]
		if name, ok := names[item.Category]; ok {
			item.Category = name
		}
		if first, rest, ok := strings.Cut(item.Key, ":"); ok {
			if key, known := keys[first]; known {
				first = key
			}
			item.Key = language.Original(first) + ":" + rest
		}
		for _, text := range []*string{&item.Name, &item.Value, &item.Note} {
			*text = states.Replace(language.Original(*text))
		}
	}
	for i, category := range s.Failed {
		if name, ok := names[category]; ok {
			s.Failed[i] = name
		}
	}
}
