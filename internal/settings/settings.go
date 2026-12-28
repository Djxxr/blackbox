// Package settings keeps the user's choices: how often to measure, how much to remember and what may be read.
package settings

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"

	"blackbox/internal/graphics"
	"blackbox/internal/language"
)

const file = "settings.json"

var (
	Intervals = []int{2, 5} // seconds
	Keeps     = []int{7, 30, 90}
	Motions   = []string{"full", "reduced"}
	Styles    = []string{"plain", "technical"}
	Languages = []string{"auto", "en", "pl", "de"}
	Modes     = []string{"simple", "full"}
	Menus     = []string{"both", "icons", "names"}
	Texts     = []string{"normal", "large"}
	Starts    = []string{"overview", "issues", "timeline", "hardware/sensors"}
	Slows     = []string{"low", "normal", "high"}
	Alerts    = []string{"off", "serious", "all"}
)

var color = regexp.MustCompile(`^#[0-9a-f]{6}$`)

type Settings struct {
	Interval int    `json:"interval"`
	Keep     int    `json:"keep"`
	Motion   string `json:"motion"`
	Style    string `json:"style"`
	Mode     string `json:"mode"`
	Updates  bool   `json:"updates"`
	Skipped  string `json:"skipped"`
	Text     string `json:"text"`
	Accent   string `json:"accent"`
	Menu     string `json:"menu"`
	Intro    bool   `json:"intro"`
	Warmth   bool   `json:"warmth"`
	Language string `json:"language"`
	Card     string `json:"card"`
	Start    string `json:"start"`
	Slow     string `json:"slow"`
	Alert    string `json:"alert"`
	Setup    bool   `json:"setup"`
	Asked    bool   `json:"asked"`
	Offered  bool   `json:"offered"`

	EventLog  bool `json:"eventLog"`
	Inventory bool `json:"inventory"`
	Window    bool `json:"window"`
	Sensors   bool `json:"sensors"`
	Outside   bool `json:"outside"`
	Frames    bool `json:"frames"`
	Network   bool `json:"network"`

	Freezes bool `json:"freezes"`

	Smart bool `json:"smart"`
	Dumps bool `json:"dumps"`
	Boot  bool `json:"boot"`
}

func Default() Settings {
	return Settings{
		Interval: 2, Keep: 30, Motion: "full", Style: "plain", Mode: "simple", Language: "en", Text: "normal", Accent: "#f3f0ea", Menu: "both", Intro: true, Warmth: true, Start: "overview", Slow: "normal", Alert: "serious",
		EventLog: true, Inventory: true, Window: true, Sensors: true, Outside: true,
	}
}

func (s Settings) valid() error {
	known := slices.Contains(Intervals, s.Interval) && slices.Contains(Keeps, s.Keep)
	for _, choice := range []struct {
		value   string
		allowed []string
	}{{s.Motion, Motions}, {s.Style, Styles}, {s.Text, Texts}, {s.Menu, Menus}, {s.Mode, Modes}, {s.Language, Languages}, {s.Start, Starts}, {s.Slow, Slows}, {s.Alert, Alerts}} {
		known = known && slices.Contains(choice.allowed, choice.value)
	}
	if !known || !color.MatchString(s.Accent) || len(s.Card) > 200 || len(s.Skipped) > 40 {
		return errors.New("unknown setting value")
	}
	return nil
}

func (s Settings) apply() {
	language.Use(s.Language)
	graphics.Use(s.Card)
}

type Store struct {
	path    string
	mutex   sync.RWMutex
	current Settings
}

func Open(directory string) (*Store, error) {
	store := &Store{path: filepath.Join(directory, file), current: Default()}
	content, err := os.ReadFile(store.path)
	if errors.Is(err, fs.ErrNotExist) {
		store.current.apply()
		return store, nil
	}
	read := Default()
	read.Language = "auto"
	read.Mode = "full"
	if err == nil {
		err = json.Unmarshal(content, &read)
	}
	if read.Start == "system/sensors" {
		read.Start = "hardware/sensors"
	}
	if err == nil {
		err = read.valid()
	}
	if err == nil {
		store.current = read
	}
	store.current.apply()
	return store, err
}

func (s *Store) Get() Settings {
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	return s.current
}

func (s *Store) Set(next Settings) error {
	if err := next.valid(); err != nil {
		return err
	}
	content, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	temporary := s.path + ".new"
	if err := os.WriteFile(temporary, content, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temporary, s.path); err != nil {
		return err
	}
	s.current = next
	next.apply()
	return nil
}
