package tune

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	historyFile = "tuning.json"
	mostHistory = 300
	applyWait   = 20 * time.Second
	checkEvery  = 250 * time.Millisecond
)

// Record is a change made by Blackbox.
type Record struct {
	ID     string    `json:"id"` // number of the entry
	Item   string    `json:"item"`
	Title  string    `json:"title"`
	At     time.Time `json:"at"`
	Before string    `json:"before"`
	After  string    `json:"after"`
	Labels [2]string `json:"labels"` // names of both values, because the list may have changed since then
	Undone time.Time `json:"undone"`
}

// Manager applies changes and keeps their history.
type Manager struct {
	Elevate func(arguments ...string) error

	path    string
	mutex   sync.Mutex
	history []Record
}

func Open(directory string, elevate func(...string) error) (*Manager, error) {
	manager := &Manager{Elevate: elevate, path: filepath.Join(directory, historyFile)}
	content, err := os.ReadFile(manager.path)
	if errors.Is(err, fs.ErrNotExist) {
		return manager, nil
	}
	if err == nil {
		err = json.Unmarshal(content, &manager.history)
	}
	return manager, err
}

// History returns changes from the newest.
func (m *Manager) History() []Record {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	history := slices.Clone(m.history)
	slices.Reverse(history)
	return append([]Record{}, history...)
}

// Apply makes changes and checks that they really took effect. Only what changed goes into the history.
func (m *Manager) Apply(changes []Change) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	err := m.apply(changes)
	return errors.Join(err, m.save())
}

func (m *Manager) apply(changes []Change) error {
	admin, err := NeedsAdmin(changes)
	if err != nil {
		return err
	}
	before := map[string]string{}
	for _, change := range changes {
		before[change.ID], _ = value(change.ID)
	}
	failure := Write(changes, false)
	if len(admin) > 0 {
		arguments := []string{Command}
		for _, change := range admin {
			arguments = append(arguments, change.String())
		}
		if err := m.Elevate(arguments...); err != nil {
			failure = errors.Join(failure, err)
		} else {
			wait(admin)
		}
	}
	for _, change := range changes {
		now, ok := value(change.ID)
		if !ok || now == before[change.ID] {
			if ok && now != change.Value && failure == nil {
				failure = errors.New("Windows didn't accept the change: " + m.item(change.ID).Title)
			}
			continue
		}
		item := m.item(change.ID)
		m.history = append(m.history, Record{
			ID: rand.Text(), Item: change.ID, Title: item.Title, At: time.Now(),
			Before: before[change.ID], After: now, Labels: [2]string{item.label(before[change.ID]), item.label(now)},
		})
	}
	return failure
}

// wait waits until the separate process ends. Its work shows in the settings themselves.
func wait(changes []Change) {
	for deadline := time.Now().Add(applyWait); time.Now().Before(deadline); time.Sleep(checkEvery) {
		if !slices.ContainsFunc(changes, func(change Change) bool { now, _ := value(change.ID); return now != change.Value }) {
			return
		}
	}
}

// Undo restores the value from before the change. The entry stays in the history with the date of undoing.
func (m *Manager) Undo(ids []string) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	var changes []Change
	var undone []int
	for i := len(m.history) - 1; i >= 0; i-- { // from the newest, so that the oldest value wins
		record := m.history[i]
		if !slices.Contains(ids, record.ID) || !record.Undone.IsZero() {
			continue
		}
		undone = append(undone, i)
		changes = slices.DeleteFunc(changes, func(change Change) bool { return change.ID == record.Item })
		changes = append(changes, Change{record.Item, record.Before})
	}
	if len(changes) == 0 {
		return errors.New("this change is no longer on the list")
	}
	size := len(m.history)
	err := m.apply(changes)
	m.history = m.history[:size] // undoing isn't a new change
	for _, i := range undone {
		if now, _ := value(m.history[i].Item); slices.Contains(changes, Change{m.history[i].Item, now}) {
			m.history[i].Undone = time.Now()
		}
	}
	return errors.Join(err, m.save())
}

func (m *Manager) save() error {
	m.history = m.history[max(0, len(m.history)-mostHistory):]
	content, err := json.Marshal(m.history)
	if err != nil {
		return err
	}
	temporary := m.path + ".new"
	if err := os.WriteFile(temporary, content, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, m.path)
}

func (m *Manager) item(id string) Item {
	for _, tweak := range catalog() {
		if tweak.ID == id {
			return tweak.Item
		}
	}
	return Item{ID: id, Title: id}
}

func (i Item) label(value string) string {
	for _, option := range i.Options {
		if option.Value == value {
			return option.Label
		}
	}
	return "other value"
}
