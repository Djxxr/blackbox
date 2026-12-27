// Package settings trzyma wybory użytkownika: jak często mierzyć, ile pamiętać i co wolno czytać.
package settings

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"blackbox/internal/graphics"
	"blackbox/internal/language"
)

const file = "settings.json"

// Interval i Keep mają stałe listy, bo od tych wartości zależy rozpoznawanie zacięć i rozmiar historii.
var (
	Intervals = []int{2, 5}      // sekundy
	Keeps     = []int{7, 30, 90} // dni
	Motions   = []string{"full", "reduced"}
	Styles    = []string{"plain", "technical"}
	Languages = []string{"auto", "en", "pl", "de"}
	Modes     = []string{"simple", "full"}
	Texts     = []string{"normal", "large"}
	Starts    = []string{"overview", "issues", "timeline", "hardware/sensors"}
	Slows     = []string{"low", "normal", "high"} // jak łatwo uznać chwilę za freeze
	Alerts    = []string{"off", "serious", "all"}
)

type Settings struct {
	Interval int    `json:"interval"`
	Keep     int    `json:"keep"`
	Motion   string `json:"motion"`
	Style    string `json:"style"`   // zwykły język albo surowe wpisy
	Mode     string `json:"mode"`    // prosty pokazuje najważniejsze miejsca, pełny wszystkie
	Updates  bool   `json:"updates"` // raz na dobę pytaj o nową wersję
	Text     string `json:"text"`
	Language string `json:"language"`
	Card     string `json:"card"`  // nazwa głównej karty graficznej, puste znaczy automatycznie
	Start    string `json:"start"` // widok po otwarciu okna
	Slow     string `json:"slow"`
	Alert    string `json:"alert"`   // o czym powiadamiać
	Setup    bool   `json:"setup"`   // czy konfigurator został już pokazany
	Asked    bool   `json:"asked"`   // czy padło pytanie o sprawdzanie nowych wersji
	Offered  bool   `json:"offered"` // czy padło pytanie o sterownik czujników

	// Dostęp podstawowy, na zwykłym koncie.
	EventLog  bool `json:"eventLog"`
	Inventory bool `json:"inventory"`
	Window    bool `json:"window"` // nazwa programu na pierwszym planie
	Sensors   bool `json:"sensors"`
	Outside   bool `json:"outside"` // czujniki od LibreHardwareMonitor i HWiNFO na tym komputerze
	Frames    bool `json:"frames"`  // FPS w grach
	Network   bool `json:"network"` // pingi do routera i internetu; jedyne, co wychodzi z komputera, więc domyślnie wyłączone

	// Dostęp głębszy. Działa tylko podczas Deep scan, za zgodą systemu i za każdym razem od nowa.
	Smart bool `json:"smart"`
	Dumps bool `json:"dumps"`
	Boot  bool `json:"boot"`
}

func Default() Settings {
	return Settings{
		Interval: 2, Keep: 30, Motion: "full", Style: "plain", Mode: "simple", Language: "en", Text: "normal", Start: "overview", Slow: "normal", Alert: "serious",
		EventLog: true, Inventory: true, Window: true, Sensors: true, Outside: true,
	}
}

func (s Settings) valid() error {
	known := slices.Contains(Intervals, s.Interval) && slices.Contains(Keeps, s.Keep)
	for _, choice := range []struct {
		value   string
		allowed []string
	}{{s.Motion, Motions}, {s.Style, Styles}, {s.Text, Texts}, {s.Mode, Modes}, {s.Language, Languages}, {s.Start, Starts}, {s.Slow, Slows}, {s.Alert, Alerts}} {
		known = known && slices.Contains(choice.allowed, choice.value)
	}
	if !known || len(s.Card) > 200 {
		return errors.New("unknown setting value")
	}
	return nil
}

// apply ustawia to, z czego korzysta cały program.
func (s Settings) apply() {
	language.Use(s.Language)
	graphics.Use(s.Card)
}

// Store oddaje aktualne ustawienia wielu wątkom naraz.
type Store struct {
	path    string
	mutex   sync.RWMutex
	current Settings
}

// Open czyta ustawienia. Brakujące pola dostają wartości domyślne, a uszkodzony plik nie blokuje startu.
func Open(directory string) (*Store, error) {
	store := &Store{path: filepath.Join(directory, file), current: Default()}
	content, err := os.ReadFile(store.path)
	if errors.Is(err, fs.ErrNotExist) {
		store.current.apply()
		return store, nil
	}
	read := Default()
	read.Language = "auto" // versions before the choice of language followed the system
	read.Mode = "full"     // kto używał wersji bez trybów, ma dalej wszystko
	if err == nil {
		err = json.Unmarshal(content, &read)
	}
	if read.Start == "system/sensors" { // do 0.8 Sensors były w System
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
