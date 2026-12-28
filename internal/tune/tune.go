// Package tune changes system settings, but only those from a closed list and only on a clear command.
package tune

import (
	"errors"
	"fmt"
	"strings"
)

type Effect string

const (
	Real   Effect = "real"
	Small  Effect = "small"
	Taste  Effect = "taste"
	Steady Effect = "steady"
)

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Item struct {
	ID        string   `json:"id"`
	Group     string   `json:"group"`
	Title     string   `json:"title"`
	Note      string   `json:"note"`
	Cost      string   `json:"cost"`
	Effect    Effect   `json:"effect"`
	Options   []Option `json:"options"`
	Current   string   `json:"current"`
	Suggested string   `json:"suggested"`
	Admin     bool     `json:"admin"`
	Needs     string   `json:"needs"`
}

type tweak struct {
	Item
	read  func() (string, error)
	write func(value string) error
	exact bool
}

const Command = "tune"

const raw = "raw:"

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

type Change struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

func (c Change) String() string { return c.ID + "=" + c.Value }

func Parse(text string) (Change, error) {
	id, value, found := strings.Cut(text, "=")
	if !found || id == "" || value == "" {
		return Change{}, errors.New("unintelligible change")
	}
	return Change{id, value}, nil
}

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
