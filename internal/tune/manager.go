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

// Record to zmiana zrobiona przez Blackboxa.
type Record struct {
	ID     string    `json:"id"` // numer wpisu
	Item   string    `json:"item"`
	Title  string    `json:"title"`
	At     time.Time `json:"at"`
	Before string    `json:"before"`
	After  string    `json:"after"`
	Labels [2]string `json:"labels"` // nazwy obu wartości, bo lista mogła się od tamtej pory zmienić
	Undone time.Time `json:"undone"`
}

// Manager stosuje zmiany i prowadzi ich historię.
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

// History zwraca zmiany od najnowszej.
func (m *Manager) History() []Record {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	history := slices.Clone(m.history)
	slices.Reverse(history)
	return append([]Record{}, history...)
}

// Apply robi zmiany i sprawdza, czy naprawdę weszły w życie. Do historii trafia tylko to, co się zmieniło.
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

// wait czeka, aż osobny proces skończy. Jego pracę widać po samych ustawieniach.
func wait(changes []Change) {
	for deadline := time.Now().Add(applyWait); time.Now().Before(deadline); time.Sleep(checkEvery) {
		if !slices.ContainsFunc(changes, func(change Change) bool { now, _ := value(change.ID); return now != change.Value }) {
			return
		}
	}
}

// Undo przywraca wartość sprzed zmiany. Wpis zostaje w historii z datą cofnięcia.
func (m *Manager) Undo(ids []string) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	var changes []Change
	var undone []int
	for i := len(m.history) - 1; i >= 0; i-- { // od najnowszej, żeby wygrała najstarsza wartość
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
	m.history = m.history[:size] // cofnięcie nie jest nową zmianą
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
