// Package tune changes system settings, but only those from a closed list and only on a clear command.
//
// Each setting describes what it does, how much it really gives and what is lost. Before a change the previous value
// is remembered, so everything can be undone. Things that weaken the computer's protection are left out on purpose.
package tune

import (
	"errors"
	"fmt"
	"strings"
)

// Effect says honestly what to expect.
type Effect string

const (
	Real   Effect = "real"   // can be measured or felt
	Small  Effect = "small"  // measurable only in some situations
	Taste  Effect = "taste"  // a matter of taste, not speed
	Steady Effect = "steady" // this is about stability, not speed
)

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Item is one setting as the window sees it.
type Item struct {
	ID        string   `json:"id"`
	Group     string   `json:"group"`
	Title     string   `json:"title"`
	Note      string   `json:"note"`
	Cost      string   `json:"cost"` // what is lost, empty text when nothing
	Effect    Effect   `json:"effect"`
	Options   []Option `json:"options"`
	Current   string   `json:"current"`
	Suggested string   `json:"suggested"` // a value worth considering, empty text without a suggestion
	Admin     bool     `json:"admin"`
	Needs     string   `json:"needs"` // "restart" or "logout" if the change doesn't work right away
}

// tweak is a setting together with the way of reading and writing it.
type tweak struct {
	Item
	read  func() (string, error)
	write func(value string) error
	exact bool // can also restore a value from outside the list
}

// Command is the command with which Blackbox starts itself as administrator to save settings.
const Command = "tune"

// raw comes before a value from outside the list, e.g. set by another program. It lets us restore it exactly later.
const raw = "raw:"

// Items reads all the settings that exist on this computer.
func Items() []Item {
	var items []Item
	for _, tweak := range catalog() {
		if value, err := tweak.read(); err == nil {
			tweak.Current = value
			items = append(items, tweak.Item)
		}
	}
	return items
}

func (t tweak) accepts(value string) bool {
	for _, option := range t.Options {
		if option.Value == value {
			return true
		}
	}
	return t.exact && strings.HasPrefix(value, raw)
}

// Change is one change to make.
type Change struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

func (c Change) String() string { return c.ID + "=" + c.Value }

// Parse odwraca String.
func Parse(text string) (Change, error) {
	id, value, found := strings.Cut(text, "=")
	if !found || id == "" || value == "" {
		return Change{}, errors.New("unintelligible change")
	}
	return Change{id, value}, nil
}

// plan checks changes and joins them with settings. One bad change stops everything before anything happens.
func plan(changes []Change) ([]tweak, error) {
	known := map[string]tweak{}
	for _, tweak := range catalog() {
		known[tweak.ID] = tweak
	}
	var tweaks []tweak
	for _, change := range changes {
		tweak, found := known[change.ID]
		if !found || !tweak.accepts(change.Value) {
			return nil, fmt.Errorf("unknown setting %s", change)
		}
		tweaks = append(tweaks, tweak)
	}
	return tweaks, nil
}

// Write saves changes in this process. `admin` picks those that need an administrator, or the remaining ones.
func Write(changes []Change, admin bool) error {
	tweaks, err := plan(changes)
	if err != nil {
		return err
	}
	var failures error
	for i, tweak := range tweaks {
		if tweak.Admin != admin {
			continue
		}
		if err := tweak.write(changes[i].Value); err != nil {
			failures = errors.Join(failures, fmt.Errorf("%s: %w", tweak.Title, err))
		}
	}
	return failures
}

// NeedsAdmin picks the changes a standard account can't make.
func NeedsAdmin(changes []Change) ([]Change, error) {
	tweaks, err := plan(changes)
	var admin []Change
	for i, tweak := range tweaks {
		if tweak.Admin {
			admin = append(admin, changes[i])
		}
	}
	return admin, err
}

// value reads one setting again.
func value(id string) (string, bool) {
	for _, tweak := range catalog() {
		if tweak.ID == id {
			value, err := tweak.read()
			return value, err == nil
		}
	}
	return "", false
}

func onOff(on, off string) []Option { return []Option{{"on", on}, {"off", off}} }
