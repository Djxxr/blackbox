package box

import (
	"strings"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/disks"
	"blackbox/internal/sensors"
)

const disksEvery = 6 * time.Hour

// watchDisks reads the disks a few times a day. Full SMART comes from the Sensors service, without it only what a standard account may see.
func (b *Box) watchDisks() {
	if !b.settings.Get().Sensors {
		return
	}
	notes := b.Disks.Refresh()
	if shared, ok := sensors.ReadShared(); ok && len(shared.Disks) > 0 {
		notes = append(notes, b.Disks.Add(shared.Disks, time.Now())...)
	}
	b.warnDisks(notes)
}

// RefreshDisks works when the window asks.
func (b *Box) RefreshDisks() { b.watchDisks() }

func (b *Box) noteDisks(list []disks.Health) { b.warnDisks(b.Disks.Add(list, time.Now())) }

func (b *Box) warnDisks(notes []disks.Note) {
	if len(notes) > 0 {
		b.tell(Alert{Serious: true, Title: notes[0].Text, Text: "Click to see disk health.", Place: "hardware/disks"})
	}
}

// deepHealth takes the reading straight from the disks, and where one said nothing, what Windows or smartctl knows about it.
func deepHealth(report deep.Report) []disks.Health {
	list := report.Health
	if len(list) == 0 {
		list, _ = disks.Read()
	}
	result := []disks.Health{}
	for _, one := range list {
		if !one.Known() {
			fillSilent(&one, report.Disks)
		}
		if one.Known() || one.Reason != "" {
			result = append(result, one)
		}
	}
	return result
}

func fillSilent(one *disks.Health, known []deep.Disk) {
	for _, disk := range known {
		if disk.Name == "" || !strings.Contains(one.Name, disk.Name) && !strings.Contains(disk.Name, one.Name) {
			continue
		}
		one.Failing, one.Hours, one.Errors = !disk.Healthy && disk.Status != "" && disk.Status != "Unknown", disk.Hours, disk.Errors
		if disk.Wear != nil {
			wear := int(*disk.Wear)
			one.Wear = &wear
		}
		if disk.Temperature != nil {
			degrees := int(*disk.Temperature)
			one.Temperature = &degrees
		}
		if one.Known() {
			one.Reason = ""
		}
		return
	}
}
