// Package watch catches freezes by itself, in the background, and keeps the ones that really happened.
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

type State struct {
	On       bool   `json:"on"`
	Running  bool   `json:"running"`
	Admin    bool   `json:"admin"`
	Outdated bool   `json:"outdated"`
	Problem  string `json:"problem"`
	Step     string `json:"step"`
	Failure  string `json:"failure"`
}

type Record struct {
	Version string         `json:"version"`
	Problem string         `json:"problem"`
	Caught  []trace.Caught `json:"caught"`
	Boots   []deep.BootRun `json:"boots"`
}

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

type Manager struct {
	Version   string
	Directory string
	Elevate   func(arguments ...string) error
	Declined  error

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

func (m *Manager) Caught(since time.Time) []trace.Caught {
	record, err := load(m.path())
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(record.Caught, func(one trace.Caught) bool { return !one.At.After(since) })
}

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
