// Package events takes from the system log what explains issues: crashes, power losses,
// hardware errors, updates. The log reaches back, so the time before installing is visible too.
package events

import (
	"cmp"
	"slices"
	"time"
)

type Kind string

const (
	Crash    Kind = "crash"    // a program closed or hung
	Hardware Kind = "hardware" // disk, memory, graphics card
	Power    Kind = "power"    // sudden power-off, Blue Screen
	Update   Kind = "update"   // installation or update
	Boot     Kind = "boot"     // an ordinary boot
)

// Type says exactly what the system recorded. The explanations in package diagnose are based on it.
type Type string

const (
	PowerLoss     Type = "power-loss"
	BlueScreen    Type = "blue-screen"
	Suspect       Type = "suspect" // a driver that Windows itself linked with a Blue Screen
	AppCrash      Type = "app-crash"
	AppHang       Type = "app-hang"
	ServiceCrash  Type = "service-crash"
	OutOfMemory   Type = "out-of-memory"
	GraphicsReset Type = "graphics-reset"
	DiskBad       Type = "disk-bad"
	DiskErrors    Type = "disk-errors"
	FilesDamaged  Type = "files-damaged"
	HardwareError Type = "hardware-error"
	HardwareFixed Type = "hardware-fixed" // an error the hardware corrected by itself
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
	Module  string  `json:"module,omitempty"` // the file in which the program crashed
	Code    string  `json:"code,omitempty"`   // error code, hexadecimal
	Source  string  `json:"source,omitempty"` // where the entry comes from
	Raw     []Field `json:"raw,omitempty"`    // the entry as the system wrote it
}

type Field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Field returns a raw value from the entry or empty text.
func (e Event) Field(name string) string {
	for _, field := range e.Raw {
		if field.Name == name {
			return field.Value
		}
	}
	return ""
}

// Since returns events from the given moment, from the oldest. An error means that the system log
// couldn't be read, so no events don't prove that all was quiet.
func Since(from time.Time) ([]Event, error) {
	found, err := collect(from)
	found = slices.DeleteFunc(found, func(event Event) bool { return event.Time.Before(from) })
	return Merge(nil, found), err
}

func compare(a, b Event) int {
	return cmp.Or(a.Time.Compare(b.Time), cmp.Compare(a.Title, b.Title), cmp.Compare(a.Detail, b.Detail))
}

// Merge adds new events to the known ones. A moment read again replaces what was known about it,
// because a newer version of the program may get more out of an entry and call it differently.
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
