// Package apps instaluje, aktualizuje i usuwa programy przez menedżera pakietów systemu.
//
// Blackbox nie ma własnego katalogu programów ani serwera. Na Windowsie pracuje winget, a na Linuksie menedżer
// dystrybucji i Flatpak, więc pliki pochodzą prosto od nich, razem ze sprawdzeniem sum kontrolnych.
package apps

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

// App to jeden zainstalowany albo znaleziony program.
type App struct {
	ID        string `json:"id"` // nazwa pakietu, a na Windowsie identyfikator winget
	Name      string `json:"name"`
	Version   string `json:"version"`
	Available string `json:"available"` // nowsza wersja, pusty tekst gdy jej nie ma
	Source    string `json:"source"`    // skąd da się go zainstalować ponownie, pusty tekst gdy znikąd
	Publisher string `json:"publisher"`
	Size      int64  `json:"size"` // bajty, zero gdy system tego nie podaje
	Installed string `json:"installed"`
	System    bool   `json:"system"` // część systemu, więc lepiej jej nie ruszać

	Location string `json:"-"`
}

// Operation to rodzaj pracy menedżera pakietów.
type Operation string

const (
	Install Operation = "install"
	Update  Operation = "update"
	Remove  Operation = "remove"
)

const (
	// Command to komenda procesu z prawami administratora, który wykonuje całą listę za jedną zgodą.
	Command = "apps"

	listLimit   = 90 * time.Second
	searchLimit = 40 * time.Second
	workLimit   = 40 * time.Minute
	mostAtOnce  = 200
	mostFound   = 40
)

var (
	ErrNoManager = errors.New("there is no package manager here that Blackbox knows")
	// Nazwa pakietu nie może zacząć się od myślnika, bo menedżer wziąłby ją za opcję.
	properID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+:@~-]{0,199}$`)
	properQ  = regexp.MustCompile(`^[\pL\pN][\pL\pN .,+#_-]{0,79}$`)
)

// Proper mówi, czy to może być nazwa pakietu.
func Proper(id string) bool { return properID.MatchString(id) }

// manager to jeden menedżer pakietów.
type manager interface {
	name() string
	installed(ctx context.Context) ([]App, error)
	search(ctx context.Context, text string) ([]App, error)
	// run wykonuje jedną czynność na jednym pakiecie. Pusty identyfikator przy Update to cały system.
	run(ctx context.Context, operation Operation, app App) error
	// whole znaczy, że aktualizować wolno tylko wszystko naraz.
	whole() bool
}

// Managers podaje nazwy menedżerów, które tu działają.
func Managers() []string {
	names := []string{}
	for _, manager := range managers() {
		names = append(names, manager.name())
	}
	return names
}

// List zwraca zainstalowane programy ze wszystkich menedżerów.
func List() ([]App, error) {
	ctx, cancel := context.WithTimeout(context.Background(), listLimit)
	defer cancel()
	found := managers()
	if len(found) == 0 {
		return nil, ErrNoManager
	}
	var all []App
	var failure error
	for _, manager := range found {
		apps, err := manager.installed(ctx)
		if err != nil {
			failure = errors.Join(failure, err)
		}
		all = append(all, apps...)
	}
	slices.SortStableFunc(all, func(a, b App) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	if len(all) > 0 {
		failure = nil
	}
	return all, failure
}

// Search pyta menedżera o programy pasujące do tekstu.
func Search(text string) ([]App, error) {
	text = strings.TrimSpace(text)
	if !properQ.MatchString(text) {
		return nil, errors.New("type a program name without special characters")
	}
	ctx, cancel := context.WithTimeout(context.Background(), searchLimit)
	defer cancel()
	found := managers()
	if len(found) == 0 {
		return nil, ErrNoManager
	}
	all := []App{}
	var failure error
	for _, manager := range found {
		apps, err := manager.search(ctx, text)
		failure = errors.Join(failure, err)
		all = append(all, apps...)
	}
	if len(all) > 0 {
		failure = nil
	}
	return best(all, text), failure
}

// best ustawia na początku te, których nazwa naprawdę pasuje. Menedżery szukają też w opisach.
func best(all []App, text string) []App {
	text = strings.ToLower(text)
	rank := func(app App) int {
		name, id := strings.ToLower(app.Name), strings.ToLower(app.ID)
		switch {
		case name == text || id == text:
			return 0
		case strings.HasPrefix(name, text):
			return 1
		case strings.Contains(name, text) || strings.Contains(id, text):
			return 2
		}
		return 3
	}
	slices.SortStableFunc(all, func(a, b App) int { return rank(a) - rank(b) })
	return all[:min(len(all), mostFound)]
}

// pick wybiera menedżera po źródle programu.
func pick(source string) (manager, error) {
	found := managers()
	for _, manager := range found {
		if manager.name() == source {
			return manager, nil
		}
	}
	if len(found) == 0 {
		return nil, ErrNoManager
	}
	return found[0], nil
}

// Trust przełącza proces administratora na programy z katalogów systemu.
func Trust() { trusted = true }

// Do wykonuje jedną czynność i czeka na jej koniec.
func Do(operation Operation, app App) error {
	ctx, cancel := context.WithTimeout(context.Background(), workLimit)
	defer cancel()
	return do(ctx, operation, app)
}

// Parse czyta zapis z App.String.
func Parse(text string) (App, error) {
	source, id, found := strings.Cut(text, ":")
	if !found || id != "" && !Proper(id) && !removable(id) {
		return App{}, errors.New("that isn't a package name")
	}
	return App{Source: source, ID: id}, nil
}

func (a App) String() string { return a.Source + ":" + a.ID }

func do(ctx context.Context, operation Operation, app App) error {
	if app.ID != "" && !Proper(app.ID) && !(operation == Remove && removable(app.ID)) {
		return errors.New("that isn't a package name")
	}
	manager, err := pick(app.Source)
	if err != nil {
		return err
	}
	return manager.run(ctx, operation, app)
}
