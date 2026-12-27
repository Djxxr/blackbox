// Package boost odciąża komputer na czas gry i po niej przywraca wszystko, jak było.
//
// Samej gry nie dotyka w żaden sposób, więc nie ma tu niczego, co mogłoby zainteresować anti-cheat.
// Stan sprzed gry leży w pliku, więc wraca także po awarii w trakcie grania.
package boost

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"blackbox/internal/meter"
)

const (
	file      = "boost.json"
	goneAfter = 3 // tyle pomiarów z rzędu bez gry znaczy, że ktoś ją zamknął
	mostNames = 40
)

// Config wybiera użytkownik. Nic nie działa, dopóki sam nie włączy i nie wskaże gier.
type Config struct {
	On    bool     `json:"on"`
	Games []string `json:"games"`
	Quiet []string `json:"quiet"` // programy, które na czas gry mają ustąpić
	Plan  bool     `json:"plan"`  // szybki plan zasilania na czas gry
	// Except to gry, dla których coś ma zostać po staremu.
	Except map[string]Except `json:"except,omitempty"`
}

type Except struct {
	Plan  bool `json:"plan"`  // bez zmiany planu
	Quiet bool `json:"quiet"` // programy w tle bez zmian
}

type quieted struct {
	ID       meter.ID `json:"id"`
	Name     string   `json:"name"`
	Priority uint32   `json:"priority"`
}

// Active opisuje trwającą grę i to, co trzeba po niej przywrócić.
type Active struct {
	Game  string    `json:"game"`
	Since time.Time `json:"since"`
	Plan  string    `json:"plan"` // plan sprzed gry, pusty gdy nic nie zmieniono
	Quiet []quieted `json:"quiet"`
}

// System to czynności, które Boost zleca systemowi.
type System struct {
	Plan      func() string
	SetPlan   func(string) error
	Fast      string // identyfikator szybkiego planu
	Quiet     func(meter.ID) (uint32, error)
	Normal    func(meter.ID, uint32) error
	Protected func(name string) bool // programy, których nie wolno ruszać
}

type Boost struct {
	system System
	path   string

	mutex  sync.Mutex
	config Config
	active *Active
	gone   int
	failed map[meter.ID]bool // cudze procesy, na które system nie pozwolił
}

type saved struct {
	Config Config  `json:"config"`
	Active *Active `json:"active"`
}

// Open czyta wybór użytkownika i cofa zmiany po grze, której koniec przegapiono.
func Open(directory string, system System) (*Boost, error) {
	boost := &Boost{system: system, path: filepath.Join(directory, file), failed: map[meter.ID]bool{}, config: Config{Plan: true}}
	content, err := os.ReadFile(boost.path)
	if errors.Is(err, fs.ErrNotExist) {
		return boost, nil
	}
	var state saved
	if err == nil {
		err = json.Unmarshal(content, &state)
	}
	if err != nil {
		return boost, err
	}
	boost.config, boost.active = state.Config, state.Active
	if boost.active != nil {
		boost.restore()
	}
	return boost, nil
}

func (b *Boost) Config() Config {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.config
}

// Active zwraca trwającą grę albo nil.
func (b *Boost) Active() *Active {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	if b.active == nil {
		return nil
	}
	copied := *b.active
	copied.Quiet = slices.Clone(copied.Quiet)
	return &copied
}

func (b *Boost) Set(config Config) error {
	for _, list := range [][]string{config.Games, config.Quiet} {
		if len(list) > mostNames {
			return errors.New("too many programs on the list")
		}
		for _, name := range list {
			if name == "" || len(name) > 200 || strings.ContainsAny(name, `\/`) {
				return errors.New("that isn't a program name")
			}
		}
	}
	if len(config.Except) > mostNames {
		return errors.New("too many games on the list")
	}
	for name := range config.Except {
		if !slices.Contains(config.Games, name) {
			delete(config.Except, name)
		}
	}
	for _, name := range config.Quiet {
		if b.system.Protected(name) {
			return errors.New(name + " is needed by the system, so it can't give way")
		}
		if slices.Contains(config.Games, name) {
			return errors.New(name + " is on the list of games")
		}
	}
	b.mutex.Lock()
	defer b.mutex.Unlock()
	if b.active != nil { // nowe zasady zaczną się od czystego stanu
		b.restore()
	}
	b.config = config
	return b.save()
}

// Names to programy, o które warto pytać przy każdym pomiarze. Puste, gdy Boost jest wyłączony.
func (b *Boost) Names() map[string]bool {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	if !b.config.On || len(b.config.Games) == 0 {
		return nil
	}
	names := map[string]bool{}
	for _, name := range slices.Concat(b.config.Games, b.config.Quiet) {
		names[name] = true
	}
	return names
}

// Tick dostaje działające programy z listy Names po każdym pomiarze.
func (b *Boost) Tick(running map[string][]meter.ID) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	game := ""
	if b.config.On {
		for _, name := range b.config.Games {
			if len(running[name]) > 0 {
				game = name
				break
			}
		}
	}
	if game == "" {
		if b.active != nil {
			if b.gone++; b.gone >= goneAfter {
				b.restore()
			}
		}
		return
	}
	b.gone = 0
	changed := false
	if b.active == nil {
		b.active = &Active{Game: game, Since: time.Now()}
		clear(b.failed)
		changed = true
		if now := b.system.Plan(); b.config.Plan && !b.config.Except[game].Plan && now != "" && now != b.system.Fast {
			b.active.Plan = now
			b.save() // najpierw zapis, potem zmiana, żeby awaria między nimi niczego nie zgubiła
			if err := b.system.SetPlan(b.system.Fast); err != nil {
				log.Printf("Game boost: %v", err)
				b.active.Plan = ""
			}
		}
	}
	quiet := b.config.Quiet
	if b.config.Except[b.active.Game].Quiet {
		quiet = nil
	}
	for _, name := range quiet {
		for _, id := range running[name] {
			if b.failed[id] || slices.ContainsFunc(b.active.Quiet, func(known quieted) bool { return known.ID == id }) {
				continue
			}
			priority, err := b.system.Quiet(id)
			if err != nil {
				b.failed[id] = true
				continue
			}
			b.active.Quiet = append(b.active.Quiet, quieted{id, name, priority})
			changed = true
		}
	}
	if changed {
		if err := b.save(); err != nil {
			log.Printf("Game boost: %v", err)
		}
	}
}

// Stop przywraca wszystko przed zamknięciem Blackboxa.
func (b *Boost) Stop() {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	if b.active != nil {
		b.restore()
	}
}

func (b *Boost) restore() {
	// Plan zmieniony ręcznie w trakcie gry to świadomy wybór, więc zostaje.
	if b.active.Plan != "" && b.system.Plan() == b.system.Fast {
		if err := b.system.SetPlan(b.active.Plan); err != nil {
			log.Printf("Game boost: %v", err)
		}
	}
	for _, known := range b.active.Quiet {
		b.system.Normal(known.ID, known.Priority) // zamkniętego programu nie ma już co przywracać
	}
	b.active, b.gone = nil, 0
	if err := b.save(); err != nil {
		log.Printf("Game boost: %v", err)
	}
}

func (b *Boost) save() error {
	content, err := json.Marshal(saved{b.config, b.active})
	if err != nil {
		return err
	}
	temporary := b.path + ".new"
	if err := os.WriteFile(temporary, content, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, b.path)
}
