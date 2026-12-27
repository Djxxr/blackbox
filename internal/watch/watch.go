// Package watch catches freezes by itself, in the background, and keeps the ones that really happened.
//
// On Windows a separate service does it, because a standard account can't hear kernel events. It takes no commands and has
// no port: it only writes one file next to itself, which everyone can read and only the administrator can change.
// On Linux Blackbox does it itself, because there the kernel shows waiting to every account.
package watch

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/trace"
)

// Commands with which Blackbox starts itself.
const (
	CommandInstall = "watch-install"
	CommandRemove  = "watch-remove"
	CommandService = "watch-service"
)

const (
	keepFor   = 60 * 24 * time.Hour
	mostKept  = 200
	waitLimit = 45 * time.Second
	checkNext = 300 * time.Millisecond
	mostFile  = 1 << 20
)

// State describes watching for the window.
type State struct {
	On       bool   `json:"on"`       // it is set up
	Running  bool   `json:"running"`  // and it is really listening
	Admin    bool   `json:"admin"`    // turning it on needs the administrator
	Outdated bool   `json:"outdated"` // the service comes from another version of Blackbox
	Problem  string `json:"problem"`
	Step     string `json:"step"` // what is happening now, empty text when nothing
	Failure  string `json:"failure"`
}

// Record is what a watcher leaves for Blackbox to read.
type Record struct {
	Version string         `json:"version"`
	Problem string         `json:"problem"`
	Caught  []trace.Caught `json:"caught"` // from the oldest
	Boots   []deep.BootRun `json:"boots"`  // what Windows wrote about its starts, from the newest
}

// add keeps the list short: two months and at most a couple of hundred.
func (r *Record) add(one trace.Caught) {
	r.Caught = slices.DeleteFunc(append(r.Caught, one), func(old trace.Caught) bool { return one.At.Sub(old.At) > keepFor })
	if extra := len(r.Caught) - mostKept; extra > 0 {
		r.Caught = slices.Delete(r.Caught, 0, extra)
	}
}

func load(path string) (Record, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Record{}, err
	}
	if info.Size() > mostFile {
		return Record{}, errors.New("the file with freezes is damaged")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return Record{}, err
	}
	var record Record
	err = json.Unmarshal(content, &record)
	return record, err
}

func (r Record) save(path string) error {
	content, err := json.Marshal(r)
	if err != nil {
		return err
	}
	fresh := path + ".new"
	if err := os.WriteFile(fresh, content, 0o644); err != nil {
		return err
	}
	return os.Rename(fresh, path)
}

// follow watches until `stop` is closed and saves every freeze to the file.
func follow(version, path string, stop <-chan struct{}, now func(running bool)) error {
	record, _ := load(path)
	record.Version, record.Problem = version, ""
	var mutex sync.Mutex
	if err := record.save(path); err != nil {
		return err
	}
	ended := make(chan struct{})
	defer close(ended)
	go followBoots(ended, func(boots []deep.BootRun) {
		mutex.Lock()
		defer mutex.Unlock()
		record.Boots = boots
		record.save(path)
	})
	now(true)
	err := trace.Watch(stop, func(one trace.Caught) {
		mutex.Lock()
		defer mutex.Unlock()
		record.add(one)
		record.save(path)
	})
	now(false)
	if err != nil {
		mutex.Lock()
		defer mutex.Unlock()
		record.Problem = err.Error()
		record.save(path)
	}
	return err
}

// Manager turns watching on and off when the window asks.
type Manager struct {
	Version   string
	Directory string
	Elevate   func(arguments ...string) error
	Declined  error // the error with which Elevate reports a refusal

	mutex   sync.Mutex
	step    string
	failure string
	inside  inside
}

func (m *Manager) State() State {
	state := m.current()
	m.mutex.Lock()
	defer m.mutex.Unlock()
	state.Step, state.Failure = m.step, m.failure
	return state
}

// Caught returns freezes newer than the given moment, from the oldest.
func (m *Manager) Caught(since time.Time) []trace.Caught {
	record, err := load(m.path())
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(record.Caught, func(one trace.Caught) bool { return !one.At.After(since) })
}

// Boots returns what the service read from the boot log of Windows.
func (m *Manager) Boots() []deep.BootRun {
	record, err := load(m.path())
	if err != nil {
		return nil
	}
	return record.Boots
}

func (m *Manager) work(step string, do func() error, done func(State) bool) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.step != "" {
		return errors.New("the previous action is still running")
	}
	m.step, m.failure = step, ""
	go func() {
		err := do()
		if err != nil && errors.Is(err, m.Declined) {
			err = errors.New("nothing changed without your approval in the Windows prompt")
		}
		if err == nil {
			err = m.wait(done)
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

func (m *Manager) wait(done func(State) bool) error {
	state := State{}
	for deadline := time.Now().Add(waitLimit); time.Now().Before(deadline); time.Sleep(checkNext) {
		if state = m.current(); done(state) {
			return nil
		}
	}
	if state.Problem != "" {
		return errors.New(state.Problem)
	}
	return errors.New("the service didn't respond")
}

const fileName = "freezes.json"

func in(directory string) string { return filepath.Join(directory, fileName) }
