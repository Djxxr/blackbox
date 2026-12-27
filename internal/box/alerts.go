package box

import (
	"slices"
	"time"

	"blackbox/internal/events"
)

// Alert is a notification about something that just happened or came to light after startup.
type Alert struct {
	Serious bool
	Title   string
	Text    string
	Place   string // address of the view in the window
}

const freshEvent = 24 * time.Hour // there is no point in notifying about older crashes

var (
	seriousTypes = []events.Type{events.BlueScreen, events.PowerLoss, events.DiskBad, events.FilesDamaged, events.HardwareError}
	otherTypes   = []events.Type{events.AppCrash, events.AppHang, events.GraphicsReset, events.DiskErrors, events.OutOfMemory}
)

// tell notifies if the user wants such notifications.
func (b *Box) tell(alert Alert) {
	choice := b.settings.Get().Alert
	if b.Notify == nil || choice == "off" || choice == "serious" && !alert.Serious {
		return
	}
	b.Notify(alert)
}

// Tell notifies about something the user asked for, so it is enough that notifications aren't turned off.
func (b *Box) Tell(alert Alert) {
	if b.Notify != nil && b.settings.Get().Alert != "off" {
		b.Notify(alert)
	}
}

// announce picks the single most important of the new entries. A series of notifications after startup would only be tiring.
func (b *Box) announce(known, merged []events.Event, now time.Time) {
	if len(known) == 0 {
		return // the first reading of the log shows the past, not news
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
		b.tell(Alert{Serious: slices.Contains(seriousTypes, best.Type), Title: best.Title, Text: "Click to see what is known and what to check.", Place: "issues"})
	}
}
