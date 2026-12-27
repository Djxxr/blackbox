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

// Interval and Keep have fixed lists, because recognizing freezes and the size of the history depend on these values.
var (
	Intervals = []int{2, 5}      // seconds
	Keeps     = []int{7, 30, 90} // days
	Motions   = []string{"full", "reduced"}
	Styles    = []string{"plain", "technical"}
	Languages = []string{"auto", "en", "pl", "de"}
	Modes     = []string{"simple", "full"}
	Menus     = []string{"both", "icons", "names"}
	Texts     = []string{"normal", "large"}
	Starts    = []string{"overview", "issues", "timeline", "hardware/sensors"}
	Slows     = []string{"low", "normal", "high"} // how easily a moment counts as a freeze
	Alerts    = []string{"off", "serious", "all"}
)

var color = regexp.MustCompile(`^#[0-9a-f]{6}$`)

type Settings struct {
	Interval int    `json:"interval"`
	Keep     int    `json:"keep"`
	Motion   string `json:"motion"`
	Style    string `json:"style"`   // plain language or raw entries
	Mode     string `json:"mode"`    // simple shows the most important places, full shows all of them
	Updates  bool   `json:"updates"` // ask about a new version when the window opens and once a day
	Skipped  string `json:"skipped"` // the version someone doesn't want to hear about
	Text     string `json:"text"`
	Accent   string `json:"accent"` // the color of buttons, lines and charts, #rrggbb
	Menu     string `json:"menu"`   // icons, names or both at the top of the window
	Intro    bool   `json:"intro"`  // the short animation when the window opens
	Warmth   bool   `json:"warmth"` // parts on the diagram glow with their temperature
	Language string `json:"language"`
	Card     string `json:"card"`  // name of the main graphics card, empty means automatic
	Start    string `json:"start"` // the view after the window opens
	Slow     string `json:"slow"`
	Alert    string `json:"alert"`   // what to notify about
	Setup    bool   `json:"setup"`   // whether setup has been shown already
	Asked    bool   `json:"asked"`   // whether the question about checking for new versions was asked
	Offered  bool   `json:"offered"` // whether the question about the sensor driver was asked

	// Basic access, on a standard account.
	EventLog  bool `json:"eventLog"`
	Inventory bool `json:"inventory"`
	Window    bool `json:"window"` // name of the program in the foreground
	Sensors   bool `json:"sensors"`
	Outside   bool `json:"outside"` // sensors from LibreHardwareMonitor and HWiNFO on this computer
	Frames    bool `json:"frames"`  // FPS in games
	Network   bool `json:"network"` // pings to the router and the internet; the only thing that leaves the computer, so off by default

	// Watching for freezes. On Windows a service does it, and this only remembers the choice.
	Freezes bool `json:"freezes"`

	// Deeper access. It works only during a Deep scan, with the system's approval and anew each time.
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

// apply sets what the whole program uses.
func (s Settings) apply() {
	language.Use(s.Language)
	graphics.Use(s.Card)
}

// Store gives the current settings to many threads at once.
type Store struct {
	path    string
	mutex   sync.RWMutex
	current Settings
}

// Open reads the settings. Missing fields get default values, and a damaged file doesn't block the start.
func Open(directory string) (*Store, error) {
	store := &Store{path: filepath.Join(directory, file), current: Default()}
	content, err := os.ReadFile(store.path)
	if errors.Is(err, fs.ErrNotExist) {
		store.current.apply()
		return store, nil
	}
	read := Default()
	read.Language = "auto" // versions before the choice of language followed the system
	read.Mode = "full"     // whoever used a version without modes still has everything
	if err == nil {
		err = json.Unmarshal(content, &read)
	}
	if read.Start == "system/sensors" { // up to 0.8 Sensors were in System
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
