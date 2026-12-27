// Package tune zmienia ustawienia systemu, ale tylko te z zamkniętej listy i tylko na wyraźne polecenie.
//
// Każde ustawienie opisuje, co robi, ile naprawdę daje i co się traci. Przed zmianą zapamiętywana jest
// poprzednia wartość, więc wszystko da się cofnąć. Rzeczy, które osłabiają ochronę komputera, celowo tu nie trafiają.
package tune

import (
	"errors"
	"fmt"
	"strings"
)

// Effect mówi uczciwie, czego się spodziewać.
type Effect string

const (
	Real   Effect = "real"   // da się zmierzyć albo poczuć
	Small  Effect = "small"  // mierzalne tylko w niektórych sytuacjach
	Taste  Effect = "taste"  // kwestia gustu, nie szybkości
	Steady Effect = "steady" // chodzi o stabilność, a nie o szybkość
)

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Item to jedno ustawienie tak, jak widzi je okno.
type Item struct {
	ID        string   `json:"id"`
	Group     string   `json:"group"`
	Title     string   `json:"title"`
	Note      string   `json:"note"`
	Cost      string   `json:"cost"` // co się traci, pusty tekst gdy nic
	Effect    Effect   `json:"effect"`
	Options   []Option `json:"options"`
	Current   string   `json:"current"`
	Suggested string   `json:"suggested"` // wartość, którą warto rozważyć, pusty tekst gdy bez wskazania
	Admin     bool     `json:"admin"`
	Needs     string   `json:"needs"` // "restart" albo "logout", jeśli zmiana nie działa od razu
}

// tweak to ustawienie razem ze sposobem czytania i zapisywania.
type tweak struct {
	Item
	read  func() (string, error)
	write func(value string) error
	exact bool // umie przywrócić też wartość spoza listy
}

// Command to komenda, z którą Blackbox uruchamia sam siebie jako administrator, żeby zapisać ustawienia.
const Command = "tune"

// raw poprzedza wartość spoza listy, np. ustawioną innym programem. Pozwala ją potem dokładnie przywrócić.
const raw = "raw:"

// Items czyta wszystkie ustawienia, które istnieją na tym komputerze.
func Items() []Item {
	var items []Item
	for _, tweak := range catalog() {
		if value, err := tweak.read(); err == nil {
			tweak.Current = value
			items = append(items, tweak.Item)
		}
	}
	return items
}

func (t tweak) accepts(value string) bool {
	for _, option := range t.Options {
		if option.Value == value {
			return true
		}
	}
	return t.exact && strings.HasPrefix(value, raw)
}

// Change to jedna zmiana do zrobienia.
type Change struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

func (c Change) String() string { return c.ID + "=" + c.Value }

// Parse odwraca String.
func Parse(text string) (Change, error) {
	id, value, found := strings.Cut(text, "=")
	if !found || id == "" || value == "" {
		return Change{}, errors.New("niezrozumiała zmiana")
	}
	return Change{id, value}, nil
}

// plan sprawdza zmiany i łączy je z ustawieniami. Jedna zła zmiana zatrzymuje całość, zanim cokolwiek się stanie.
func plan(changes []Change) ([]tweak, error) {
	known := map[string]tweak{}
	for _, tweak := range catalog() {
		known[tweak.ID] = tweak
	}
	var tweaks []tweak
	for _, change := range changes {
		tweak, found := known[change.ID]
		if !found || !tweak.accepts(change.Value) {
			return nil, fmt.Errorf("nieznane ustawienie %s", change)
		}
		tweaks = append(tweaks, tweak)
	}
	return tweaks, nil
}

// Write zapisuje zmiany w tym procesie. `admin` wybiera te, które wymagają administratora, albo te pozostałe.
func Write(changes []Change, admin bool) error {
	tweaks, err := plan(changes)
	if err != nil {
		return err
	}
	var failures error
	for i, tweak := range tweaks {
		if tweak.Admin != admin {
			continue
		}
		if err := tweak.write(changes[i].Value); err != nil {
			failures = errors.Join(failures, fmt.Errorf("%s: %w", tweak.Title, err))
		}
	}
	return failures
}

// NeedsAdmin wybiera zmiany, których nie zrobi zwykłe konto.
func NeedsAdmin(changes []Change) ([]Change, error) {
	tweaks, err := plan(changes)
	var admin []Change
	for i, tweak := range tweaks {
		if tweak.Admin {
			admin = append(admin, changes[i])
		}
	}
	return admin, err
}

// value czyta jedno ustawienie na nowo.
func value(id string) (string, bool) {
	for _, tweak := range catalog() {
		if tweak.ID == id {
			value, err := tweak.read()
			return value, err == nil
		}
	}
	return "", false
}

func onOff(on, off string) []Option { return []Option{{"on", on}, {"off", off}} }
