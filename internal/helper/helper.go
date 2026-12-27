// Package helper zajmuje się usługą Blackbox Sensors: małym procesem z prawami administratora,
// który przez sterownik PawnIO czyta czujniki i wystawia same liczby.
//
// Usługa niczego nie przyjmuje od reszty programu: nie ma portu, plików z poleceniami ani ustawień,
// więc program ze zwykłego konta nie może jej użyć do niczego poza przeczytaniem temperatury.
package helper

import (
	"errors"
	"sync"
	"time"
)

type Status string

const (
	Missing Status = "missing"
	Stopped Status = "stopped"
	Running Status = "running"
)

// State opisuje sterownik i usługę dla okna.
type State struct {
	Supported bool   `json:"supported"`
	Driver    string `json:"driver"` // wersja PawnIO albo pusty tekst
	Service   Status `json:"service"`
	Outdated  bool   `json:"outdated"` // usługa pochodzi z innej wersji Blackboxa
	Chip      string `json:"chip"`
	Board     string `json:"board"`
	Readings  int    `json:"readings"`
	Problem   string `json:"problem"`
	Step      string `json:"step"` // co się właśnie dzieje, pusty tekst gdy nic
	Failure   string `json:"failure"`
}

// Komendy, z którymi Blackbox uruchamia sam siebie jako administrator.
const (
	CommandInstall = "sensors-install"
	CommandRemove  = "sensors-remove"
	CommandRetry   = "sensors-retry"
	CommandService = "sensors-service"
)

const (
	installLimit = 5 * time.Minute
	serviceLimit = 45 * time.Second
	checkEvery   = 300 * time.Millisecond
)

// Manager prowadzi instalację krok po kroku. Każdy krok potwierdza człowiek w oknie Windowsa.
type Manager struct {
	Version  string
	Elevate  func(arguments ...string) error
	Declined error // błąd, którym Elevate zgłasza odmowę

	mutex   sync.Mutex
	step    string
	failure string
}

func (m *Manager) State() State {
	state := current(m.Version)
	m.mutex.Lock()
	defer m.mutex.Unlock()
	state.Step, state.Failure = m.step, m.failure
	return state
}

var errBusy = errors.New("the previous action is still running")

// start pilnuje, żeby naraz trwała jedna czynność.
func (m *Manager) start(work func() error) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.step != "" {
		return errBusy
	}
	m.step, m.failure = "Starting", ""
	go func() {
		err := work()
		if err != nil && errors.Is(err, m.Declined) {
			err = errors.New("nothing changed without your approval in the Windows prompt")
		}
		m.mutex.Lock()
		defer m.mutex.Unlock()
		m.step = ""
		if err != nil {
			m.failure = err.Error()
		}
	}()
	return nil
}

func (m *Manager) say(step string) {
	m.mutex.Lock()
	m.step = step
	m.mutex.Unlock()
}

// Install dokłada to, czego brakuje: najpierw sterownik, potem usługę.
func (m *Manager) Install() error {
	return m.start(func() error {
		if driverVersion() == "" {
			m.say("Downloading and installing PawnIO. Windows will ask for approval.")
			if err := InstallDriver(); err != nil {
				return err
			}
		}
		m.say("Installing the Blackbox Sensors service. Windows will ask for approval.")
		if err := m.Elevate(CommandInstall); err != nil {
			return err
		}
		m.say("Waiting for the first reading")
		return m.wait(func(state State) bool {
			return state.Service == Running && !state.Outdated && (state.Readings > 0 || state.Problem != "")
		}, "the service didn't start")
	})
}

// Remove usuwa usługę. Sterownik zostaje, bo mogą go używać inne programy.
func (m *Manager) Remove() error {
	return m.start(func() error {
		m.say("Removing the service. Windows will ask for approval.")
		if err := m.Elevate(CommandRemove); err != nil {
			return err
		}
		return m.wait(func(state State) bool { return state.Service == Missing }, "the service couldn't be removed")
	})
}

// Retry pozwala usłudze znów czytać po tym, jak sama się wstrzymała.
func (m *Manager) Retry() error {
	return m.start(func() error {
		m.say("Restarting the readings. Windows will ask for approval.")
		if err := m.Elevate(CommandRetry); err != nil {
			return err
		}
		return m.wait(func(state State) bool { return state.Service == Running && state.Readings > 0 }, "the sensors still aren't responding")
	})
}

func (m *Manager) wait(done func(State) bool, problem string) error {
	for deadline := time.Now().Add(serviceLimit); time.Now().Before(deadline); time.Sleep(checkEvery) {
		if done(current(m.Version)) {
			return nil
		}
	}
	if reason := lastFailure(); reason != "" {
		return errors.New(problem + ": " + reason)
	}
	return errors.New(problem)
}
