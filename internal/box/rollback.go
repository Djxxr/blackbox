package box

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/drivers"
)

const (
	rollbackFile = "rollback.json"
	leastWait    = 3 * 24 * time.Hour // it's too early to judge before that, however often the issue came
	mostWait     = 21 * 24 * time.Hour
	calmTimes    = 3 // this many usual breaks without the issue mean something
)

// Undone is a driver that was rolled back because of an issue.
type Undone struct {
	Issue   string    `json:"issue"`
	Title   string    `json:"title"`
	Device  string    `json:"device"`
	Before  string    `json:"before"`
	After   string    `json:"after"`
	At      time.Time `json:"at"`
	Restart bool      `json:"restart"`
	Pace    float64   `json:"pace"` // how many days usually passed between one time and the next, before the rollback
	Told    bool      `json:"told"`
}

// Rollback is what the window shows next to an issue.
type Rollback struct {
	Device  string  `json:"device"`
	Version string  `json:"version"`
	Undone  *Undone `json:"undone,omitempty"`
	Helped  string  `json:"helped"` // "yes", "no" or "" when it's too early to tell
	Note    string  `json:"note"`
}

func (b *Box) loadUndone() []Undone {
	var list []Undone
	if content, err := os.ReadFile(filepath.Join(b.directory, rollbackFile)); err == nil {
		json.Unmarshal(content, &list)
	}
	return list
}

func (b *Box) saveUndone(list []Undone) error {
	content, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return replace(filepath.Join(b.directory, rollbackFile), content)
}

// rollbacks finds, for each issue that began after a driver changed, the device this driver belongs to.
func (b *Box) rollbacks(issues []diagnose.Issue, now time.Time) map[string]Rollback {
	result := map[string]Rollback{}
	b.backMutex.Lock()
	undone := b.loadUndone()
	b.backMutex.Unlock()
	var devices []drivers.Device
	asked := false
	for _, issue := range issues {
		if at := slices.IndexFunc(undone, func(one Undone) bool { return one.Issue == issue.ID }); at >= 0 {
			result[issue.ID] = judged(undone[at], issue.Times, now)
			continue
		}
		if issue.Onset == nil {
			continue
		}
		for _, suspect := range issue.Onset.Suspects {
			if suspect.Strength == diagnose.Weak {
				continue
			}
			if !asked {
				devices, asked = drivers.Present(), true
			}
			if device, ok := drivers.Match(devices, suspect.Title); ok {
				result[issue.ID] = Rollback{Device: device.Name, Version: device.Version}
				break
			}
		}
	}
	return result
}

// judged compares the time since the rollback with how often the issue used to come. Times go from the newest.
func judged(one Undone, times []int64, now time.Time) Rollback {
	result := Rollback{Device: one.Device, Version: one.After, Undone: &one}
	if len(times) > 0 && times[0] > one.At.UnixMilli() {
		result.Helped = "no"
		result.Note = "The issue has come back since then, so this driver probably wasn't the reason. You can install the newer one again."
		return result
	}
	passed := now.Sub(one.At)
	needed := min(max(time.Duration(one.Pace*calmTimes*24*float64(time.Hour)), leastWait), mostWait)
	days := int(passed.Hours() / 24)
	if passed < needed {
		result.Note = fmt.Sprintf("Too early to tell. Days without the issue: %d, and it takes %d to say anything.", days, int(needed.Hours()/24+0.99))
		return result
	}
	result.Helped = "yes"
	result.Note = fmt.Sprintf("It looks like this helped. Days without the issue: %d. Wait with the next version of this driver until its maker fixes it.", days)
	return result
}

// CanRollback says whether this driver was really offered for this issue, so that the window can't ask for any other.
func (b *Box) CanRollback(id, device string) (diagnose.Issue, error) {
	now := time.Now()
	diagnosis, err := b.Diagnose(now.AddDate(0, 0, -30), now)
	if err != nil {
		return diagnose.Issue{}, err
	}
	offer, ok := diagnosis.Rollbacks[id]
	at := slices.IndexFunc(diagnosis.Issues, func(issue diagnose.Issue) bool { return issue.ID == id })
	if !ok || at < 0 || offer.Undone != nil || offer.Device != device {
		return diagnose.Issue{}, errors.New("this driver can't be rolled back from here")
	}
	return diagnosis.Issues[at], nil
}

// KeepRollback remembers a rollback, to check later whether it helped.
func (b *Box) KeepRollback(issue diagnose.Issue, result drivers.Result) error {
	pace := 0.0
	if issue.Onset != nil && issue.Onset.After > 0 {
		pace = float64(issue.Onset.Days) / float64(issue.Onset.After)
	}
	b.backMutex.Lock()
	defer b.backMutex.Unlock()
	list := slices.DeleteFunc(b.loadUndone(), func(one Undone) bool { return one.Issue == issue.ID })
	return b.saveUndone(append(list, Undone{
		Issue: issue.ID, Title: issue.Title, Device: result.Device, Before: result.Before, After: result.After, At: time.Now(), Restart: result.Restart, Pace: pace,
	}))
}

// ForgetRollback removes the note, for example to try again.
func (b *Box) ForgetRollback(id string) error {
	b.backMutex.Lock()
	defer b.backMutex.Unlock()
	return b.saveUndone(slices.DeleteFunc(b.loadUndone(), func(one Undone) bool { return one.Issue == id }))
}

// followRollbacks tells once whether a rollback helped.
func (b *Box) followRollbacks() {
	b.backMutex.Lock()
	waiting := slices.ContainsFunc(b.loadUndone(), func(one Undone) bool { return !one.Told })
	b.backMutex.Unlock()
	if !waiting || time.Since(b.backChecked) < time.Hour {
		return
	}
	b.backChecked = time.Now()
	now := time.Now()
	diagnosis, err := b.Diagnose(now.AddDate(0, 0, -45), now)
	if err != nil {
		return
	}
	b.backMutex.Lock()
	defer b.backMutex.Unlock()
	list := b.loadUndone()
	for i := range list {
		one := &list[i]
		var times []int64
		for _, issue := range diagnosis.Issues {
			if issue.ID == one.Issue {
				times = issue.Times
			}
		}
		verdict := judged(*one, times, now)
		if one.Told || verdict.Helped == "" {
			continue
		}
		one.Told = true
		title := "Going back to the previous driver seems to have helped"
		if verdict.Helped == "no" {
			title = "The issue came back despite the previous driver"
		}
		b.Tell(Alert{Title: title, Text: strings.TrimSpace(one.Title), Place: "issues"})
	}
	b.saveUndone(list)
}
