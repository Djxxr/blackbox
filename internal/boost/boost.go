// Package boost relieves the computer while a game runs and restores everything afterwards.
//
// It doesn't touch the game in any way, so there is nothing here that could interest an anti-cheat.
// The state from before the game is in a file, so it comes back also after a crash in the middle of playing.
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
	goneAfter = 3 // this many samples in a row without the game mean someone closed it
	mostNames = 40
)

// Config is chosen by the user. Nothing works until they turn it on and point to games.
type Config struct {
	On    bool     `json:"on"`
	Games []string `json:"games"`
	Quiet []string `json:"quiet"` // programs that should give way during a game
	Plan  bool     `json:"plan"`  // fast power plan during a game
	// Except holds games for which something should stay as it was.
	Except map[string]Except `json:"except,omitempty"`
}

type Except struct {
	Plan  bool `json:"plan"`  // no change of plan
	Quiet bool `json:"quiet"` // background programs unchanged
}

type quieted struct {
	ID       meter.ID `json:"id"`
	Name     string   `json:"name"`
	Priority uint32   `json:"priority"`
}

// Active describes the running game and what has to be restored after it.
type Active struct {
	Game  string    `json:"game"`
	Since time.Time `json:"since"`
	Plan  string    `json:"plan"` // the plan from before the game, empty when nothing was changed
	Quiet []quieted `json:"quiet"`
}

// System is what Boost asks the system to do.
type System struct {
	Plan      func() string
	SetPlan   func(string) error
	Fast      string // identifier of the fast plan
	Quiet     func(meter.ID) (uint32, error)
	Normal    func(meter.ID, uint32) error
	Protected func(name string) bool // programs that must not be touched
}

type Boost struct {
	system System
	path   string

	mutex  sync.Mutex
	config Config
	active *Active
	gone   int
	failed map[meter.ID]bool // other people's processes that the system didn't allow
}

type saved struct {
	Config Config  `json:"config"`
	Active *Active `json:"active"`
}

// Open reads the user's choice and undoes changes after a game whose end was missed.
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

// Active returns the running game or nil.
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
	if b.active != nil { // new rules start from a clean state
		b.restore()
	}
	b.config = config
	return b.save()
}

// Names are the programs worth asking about at each sample. Empty when Boost is off.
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

// Tick gets the running programs from the Names list after each sample.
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
			b.save() // first the record, then the change, so that a crash between them loses nothing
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

// Stop restores everything before Blackbox closes.
func (b *Boost) Stop() {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	if b.active != nil {
		b.restore()
	}
}

func (b *Boost) restore() {
	// A plan changed by hand during the game is a deliberate choice, so it stays.
	if b.active.Plan != "" && b.system.Plan() == b.system.Fast {
		if err := b.system.SetPlan(b.active.Plan); err != nil {
			log.Printf("Game boost: %v", err)
		}
	}
	for _, known := range b.active.Quiet {
		b.system.Normal(known.ID, known.Priority) // there is nothing left to restore for a closed program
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
