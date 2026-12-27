package cooling

import (
	"errors"
	"sync"
	"time"

	"blackbox/internal/service"
)

// Manager zakłada i usuwa usługę sterowania na życzenie okna.
type Manager struct {
	Version       string
	Elevate       func(arguments ...string) error
	Declined      error
	DriverReady   func() bool  // czy jest sterownik sprzętu
	DriverInstall func() error // instaluje go, gdy brakuje

	mutex   sync.Mutex
	step    string
	failure string
}

// Overview to wszystko, co okno wie o sterowaniu.
type Overview struct {
	Service  service.Status `json:"service"`
	Outdated bool           `json:"outdated"` // usługa jest z innej wersji Blackboxa
	State    *State         `json:"state"`
	Problem  string         `json:"problem"`
	Step     string         `json:"step"`
	Failure  string         `json:"failure"`
}

func (m *Manager) Overview() Overview {
	view := Overview{Service: Status()}
	m.mutex.Lock()
	view.Step, view.Failure = m.step, m.failure
	m.mutex.Unlock()
	if view.Service != service.Running {
		if view.Service == service.Stopped {
			view.Problem = LastFailure()
		}
		return view
	}
	state, err := Ask()
	if err != nil {
		if view.Problem = LastFailure(); view.Problem == "" && !errors.Is(err, ErrMissing) {
			view.Problem = err.Error()
		}
		return view
	}
	view.State, view.Outdated = &state, state.Version != m.Version
	return view
}

const startLimit = 45 * time.Second

func (m *Manager) run(work func(say func(string)) error) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.step != "" {
		return errors.New("poprzednia czynność jeszcze trwa")
	}
	m.step, m.failure = "Zaczynam", ""
	say := func(step string) {
		m.mutex.Lock()
		m.step = step
		m.mutex.Unlock()
	}
	go func() {
		err := work(say)
		if err != nil && errors.Is(err, m.Declined) {
			err = errors.New("bez Twojej zgody w oknie systemu nic się nie zmieniło")
		}
		m.mutex.Lock()
		defer m.mutex.Unlock()
		if m.step = ""; err != nil {
			m.failure = err.Error()
		}
	}()
	return nil
}

// Install zakłada usługę. Sterowanie zostaje wyłączone, dopóki człowiek nie włączy go w oknie.
func (m *Manager) Install() error {
	user, err := User()
	if err != nil {
		return err
	}
	return m.run(func(say func(string)) error {
		if !m.DriverReady() {
			say("Pobieram i instaluję PawnIO. System zapyta o zgodę.")
			if err := m.DriverInstall(); err != nil {
				return err
			}
		}
		say("Instaluję usługę Blackbox Cooling. System zapyta o zgodę.")
		if err := m.Elevate(CommandInstall, user); err != nil {
			return err
		}
		say("Rozpoznaję płytę i wentylatory")
		for deadline := time.Now().Add(startLimit); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
			if state, err := Ask(); err == nil && state.Version == m.Version {
				return nil
			}
			if failure := LastFailure(); failure != "" {
				return errors.New(failure)
			}
		}
		return errors.New("usługa nie odpowiedziała")
	})
}

func (m *Manager) Remove() error {
	return m.run(func(say func(string)) error {
		say("Oddaję wentylatory BIOS-owi i usuwam usługę. System zapyta o zgodę.")
		if err := m.Elevate(CommandRemove); err != nil {
			return err
		}
		for deadline := time.Now().Add(startLimit); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
			if Status() == service.Missing {
				return nil
			}
		}
		return errors.New("usługi nie udało się usunąć")
	})
}

// Follower mówi usłudze, w co się teraz gra. Pyta rzadko, bo zmiana profilu nie jest pilna.
type Follower struct {
	games map[string]Profile
	asked time.Time
	told  time.Time
	last  string
}

const (
	askEvery  = time.Minute
	tellEvery = 15 * time.Second
)

// Tick dostaje nazwy działających programów.
func (f *Follower) Tick(running func(names map[string]bool) map[string]bool, now time.Time) {
	if now.Sub(f.asked) >= askEvery || f.asked.IsZero() {
		f.asked, f.games = now, nil
		if state, err := Ask(); err == nil && state.Config.On {
			f.games = state.Config.Games
		}
	}
	playing := ""
	if len(f.games) > 0 {
		names := map[string]bool{}
		for name := range f.games {
			names[name] = true
		}
		for name := range running(names) {
			if playing == "" || name < playing {
				playing = name
			}
		}
	}
	if playing == "" && f.last == "" || playing == f.last && now.Sub(f.told) < tellEvery {
		return
	}
	f.last, f.told = playing, now
	Playing(playing)
}
