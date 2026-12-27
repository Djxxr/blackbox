// Package helper takes care of the Blackbox Sensors service: a small process with administrator rights
// that reads sensors through the PawnIO driver and publishes only numbers.
//
// The service takes nothing from the rest of the program: it has no port, command files or settings,
// so a program on a standard account can't use it for anything but reading a temperature.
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

// State describes the driver and the service for the window.
type State struct {
	Supported bool   `json:"supported"`
	Driver    string `json:"driver"` // the PawnIO version or empty text
	Service   Status `json:"service"`
	Outdated  bool   `json:"outdated"` // the service comes from another version of Blackbox
	Chip      string `json:"chip"`
	Board     string `json:"board"`
	Readings  int    `json:"readings"`
	Problem   string `json:"problem"`
	Step      string `json:"step"` // what is happening now, empty text when nothing
	Failure   string `json:"failure"`
}

// Commands with which Blackbox starts itself as administrator.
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

// Manager goes through the installation step by step. A person confirms each step in a Windows prompt.
type Manager struct {
	Version  string
	Elevate  func(arguments ...string) error
	Declined error // the error with which Elevate reports a refusal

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

// start makes sure that only one thing runs at a time.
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

// Install adds what is missing: first the driver, then the service.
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

// Remove removes the service. The driver stays, because other programs may use it.
func (m *Manager) Remove() error {
	return m.start(func() error {
		m.say("Removing the service. Windows will ask for approval.")
		if err := m.Elevate(CommandRemove); err != nil {
			return err
		}
		return m.wait(func(state State) bool { return state.Service == Missing }, "the service couldn't be removed")
	})
}

// Retry lets the service read again after it held itself back.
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
