// Package events wyciąga z dziennika systemu to, co tłumaczy kłopoty: awarie, zaniki prądu,
// błędy sprzętu, aktualizacje. Dziennik sięga wstecz, więc widać też czas sprzed instalacji.
package events

import (
	"cmp"
	"slices"
	"time"
)

type Kind string

const (
	Crash    Kind = "crash"    // program się zamknął albo zawiesił
	Hardware Kind = "hardware" // dysk, pamięć, karta graficzna
	Power    Kind = "power"    // nagłe wyłączenie, niebieski ekran
	Update   Kind = "update"   // instalacja albo aktualizacja
	Boot     Kind = "boot"     // zwykłe włączenie
)

// Type mówi dokładnie, co zapisał system. Na nim opierają się wyjaśnienia w pakiecie diagnose.
type Type string

const (
	PowerLoss     Type = "power-loss"
	BlueScreen    Type = "blue-screen"
	Suspect       Type = "suspect" // sterownik, który Windows sam powiązał z niebieskim ekranem
	AppCrash      Type = "app-crash"
	AppHang       Type = "app-hang"
	ServiceCrash  Type = "service-crash"
	OutOfMemory   Type = "out-of-memory"
	GraphicsReset Type = "graphics-reset"
	DiskBad       Type = "disk-bad"
	DiskErrors    Type = "disk-errors"
	FilesDamaged  Type = "files-damaged"
	HardwareError Type = "hardware-error"
	HardwareFixed Type = "hardware-fixed" // błąd, który sprzęt sam naprawił
	UpdateFailed  Type = "update-failed"
	Updated       Type = "updated"
	ServiceAdded  Type = "service-added"
	Started       Type = "started"
)

type Event struct {
	Time   time.Time `json:"time"`
	Kind   Kind      `json:"kind"`
	Type   Type      `json:"type"`
	Title  string    `json:"title"`
	Detail string    `json:"detail,omitempty"`

	Program string  `json:"program,omitempty"`
	Module  string  `json:"module,omitempty"` // plik, w którym program się wywrócił
	Code    string  `json:"code,omitempty"`   // kod błędu, szesnastkowo
	Source  string  `json:"source,omitempty"` // skąd pochodzi wpis
	Raw     []Field `json:"raw,omitempty"`    // wpis tak, jak zapisał go system
}

type Field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Field zwraca surową wartość z wpisu albo pusty tekst.
func (e Event) Field(name string) string {
	for _, field := range e.Raw {
		if field.Name == name {
			return field.Value
		}
	}
	return ""
}

// Since zwraca zdarzenia od podanej chwili, od najstarszego. Błąd znaczy, że dziennika systemu
// nie dało się przeczytać, więc brak zdarzeń nie jest dowodem na spokój.
func Since(from time.Time) ([]Event, error) {
	found, err := collect(from)
	found = slices.DeleteFunc(found, func(event Event) bool { return event.Time.Before(from) })
	return Merge(nil, found), err
}

func compare(a, b Event) int {
	return cmp.Or(a.Time.Compare(b.Time), cmp.Compare(a.Title, b.Title), cmp.Compare(a.Detail, b.Detail))
}

// Merge dokłada nowe zdarzenia do znanych. Chwila odczytana ponownie zastępuje to, co było o niej wiadomo,
// bo nowsza wersja programu potrafi wyciągnąć z wpisu więcej i inaczej go nazwać.
func Merge(known, fresh []Event) []Event {
	type occasion struct {
		time int64
		kind Kind
	}
	type identity struct {
		occasion
		title, detail string
	}
	of := func(event Event) occasion { return occasion{event.Time.UnixMilli(), event.Kind} }
	read, seen := map[occasion]bool{}, map[identity]bool{}
	for _, event := range fresh {
		read[of(event)] = true
	}
	merged := make([]Event, 0, len(known)+len(fresh))
	add := func(event Event) {
		if id := (identity{of(event), event.Title, event.Detail}); !seen[id] {
			seen[id] = true
			merged = append(merged, event)
		}
	}
	for _, event := range fresh {
		add(event)
	}
	for _, event := range known {
		if !read[of(event)] {
			add(event)
		}
	}
	slices.SortFunc(merged, compare)
	return merged
}
