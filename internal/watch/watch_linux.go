package watch

import (
	"errors"
	"sync"

	"blackbox/internal/deep"
)

// inside is watching in the program itself.
type inside struct {
	mutex   sync.Mutex
	stop    chan struct{}
	running bool
}

func (m *Manager) path() string { return in(m.Directory) }

func (m *Manager) current() State {
	m.inside.mutex.Lock()
	defer m.inside.mutex.Unlock()
	state := State{On: m.inside.stop != nil, Running: m.inside.running}
	if state.On && !state.Running {
		record, _ := load(m.path())
		state.Problem = record.Problem
	}
	return state
}

func (m *Manager) Set(on bool) error {
	m.Follow(on)
	return nil
}

// Follow starts or stops watching to match the settings.
func (m *Manager) Follow(on bool) {
	m.inside.mutex.Lock()
	defer m.inside.mutex.Unlock()
	if on == (m.inside.stop != nil) {
		return
	}
	if !on {
		close(m.inside.stop)
		m.inside.stop = nil
		return
	}
	stop := make(chan struct{})
	m.inside.stop, m.inside.running = stop, true
	go follow(m.Version, m.path(), stop, func(running bool) {
		m.inside.mutex.Lock()
		defer m.inside.mutex.Unlock()
		if m.inside.stop == stop {
			m.inside.running = running
		}
	})
}

var errLinux = errors.New("on Linux Blackbox watches without a service")

func Known(string) bool    { return false }
func Command(string) error { return errLinux }
func Serve(string) error   { return errLinux }

// followBoots has nothing to do here, because systemd tells every account.
func followBoots(<-chan struct{}, func([]deep.BootRun)) {}
