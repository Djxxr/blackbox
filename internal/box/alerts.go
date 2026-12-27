package box

import (
	"slices"
	"time"

	"blackbox/internal/events"
)

// Alert to powiadomienie o czymś, co właśnie się stało albo wyszło na jaw po starcie.
type Alert struct {
	Serious bool
	Title   string
	Text    string
	Place   string // adres widoku w oknie
}

const freshEvent = 24 * time.Hour // o starszych awariach nie ma co powiadamiać

var (
	seriousTypes = []events.Type{events.BlueScreen, events.PowerLoss, events.DiskBad, events.FilesDamaged, events.HardwareError}
	otherTypes   = []events.Type{events.AppCrash, events.AppHang, events.GraphicsReset, events.DiskErrors, events.OutOfMemory}
)

// tell powiadamia, o ile użytkownik chce takich powiadomień.
func (b *Box) tell(alert Alert) {
	choice := b.settings.Get().Alert
	if b.Notify == nil || choice == "off" || choice == "serious" && !alert.Serious {
		return
	}
	b.Notify(alert)
}

// Tell powiadamia o czymś, o co użytkownik sam prosił, więc wystarczy, że nie wyłączył powiadomień.
func (b *Box) Tell(alert Alert) {
	if b.Notify != nil && b.settings.Get().Alert != "off" {
		b.Notify(alert)
	}
}

// announce wybiera z nowych wpisów jeden najważniejszy. Seria powiadomień po starcie tylko by męczyła.
func (b *Box) announce(known, merged []events.Event, now time.Time) {
	if len(known) == 0 {
		return // pierwsze czytanie dziennika pokazuje przeszłość, a nie nowości
	}
	old := map[int64]bool{}
	for _, event := range known {
		old[event.Time.UnixMilli()] = true
	}
	var best *events.Event
	for i, event := range merged {
		serious, other := slices.Contains(seriousTypes, event.Type), slices.Contains(otherTypes, event.Type)
		if old[event.Time.UnixMilli()] || now.Sub(event.Time) > freshEvent || !serious && !other {
			continue
		}
		if best == nil || serious || !slices.Contains(seriousTypes, best.Type) {
			best = &merged[i]
		}
	}
	if best != nil {
		b.tell(Alert{Serious: slices.Contains(seriousTypes, best.Type), Title: best.Title, Text: "Kliknij, żeby zobaczyć, co wiadomo i co sprawdzić.", Place: "issues"})
	}
}
