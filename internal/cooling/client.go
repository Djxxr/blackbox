package cooling

import (
	"errors"
	"sync"
	"time"

	"blackbox/internal/service"
)

// Manager sets up and removes the control service when the window asks.
type Manager struct {
	Version       string
	Elevate       func(arguments ...string) error
	Declined      error
	DriverReady   func() bool  // whether the hardware driver is there
	DriverInstall func() error // installs it when it's missing

	mutex   sync.Mutex
	step    string
	failure string
}

// Overview is everything the window knows about control.
type Overview struct {
	Service  service.Status `json:"service"`
	Outdated bool           `json:"outdated"` // the service is from another version of Blackbox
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
		return errors.New("the previous action is still running")
	}
	m.step, m.failure = "Starting", ""
	say := func(step string) {
		m.mutex.Lock()
		m.step = step
		m.mutex.Unlock()
	}
	go func() {
		err := work(say)
		if err != nil && errors.Is(err, m.Declined) {
			err = errors.New("nothing changed without your approval in the system prompt")
		}
		m.mutex.Lock()
		defer m.mutex.Unlock()
		if m.step = ""; err != nil {
			m.failure = err.Error()
		}
	}()
	return nil
}

// Install sets up the service. Control stays off until a person turns it on in the window.
func (m *Manager) Install() error {
	user, err := User()
	if err != nil {
		return err
	}
	return m.run(func(say func(string)) error {
		if !m.DriverReady() {
			say("Downloading and installing PawnIO. The system will ask for approval.")
			if err := m.DriverInstall(); err != nil {
				return err
			}
		}
		say("Installing the Blackbox Cooling service. The system will ask for approval.")
		if err := m.Elevate(CommandInstall, user); err != nil {
			return err
		}
		say("Identifying the board and fans")
		for deadline := time.Now().Add(startLimit); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
			if state, err := Ask(); err == nil && state.Version == m.Version {
				return nil
			}
			if failure := LastFailure(); failure != "" {
				return errors.New(failure)
			}
		}
		return errors.New("the service didn't respond")
	})
}

func (m *Manager) Remove() error {
	return m.run(func(say func(string)) error {
		say("Handing the fans back to the BIOS and removing the service. The system will ask for approval.")
		if err := m.Elevate(CommandRemove); err != nil {
			return err
		}
		for deadline := time.Now().Add(startLimit); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
			if Status() == service.Missing {
				return nil
			}
		}
		return errors.New("the service couldn't be removed")
	})
}

// Follower tells the service what is being played now. It asks rarely, because a profile change isn't urgent.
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

// Tick gets the names of running programs.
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
