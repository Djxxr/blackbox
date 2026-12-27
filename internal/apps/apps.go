// Package apps installs, updates and removes programs through the system's package manager.
//
// Blackbox has no catalog of programs or server of its own. On Windows winget does the work, on Linux the distribution's
// manager and Flatpak, so files come straight from them, together with checksum verification.
package apps

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

// App is one installed or found program.
type App struct {
	ID        string `json:"id"` // the package name, on Windows the winget identifier
	Name      string `json:"name"`
	Version   string `json:"version"`
	Available string `json:"available"` // a newer version, empty when there is none
	Source    string `json:"source"`    // where it can be installed from again, empty when nowhere
	Publisher string `json:"publisher"`
	Size      int64  `json:"size"` // bytes, zero when the system doesn't say
	Installed string `json:"installed"`
	System    bool   `json:"system"` // a part of the system, better left alone

	Location string `json:"-"`
}

// Operation is a kind of work for a package manager.
type Operation string

const (
	Install Operation = "install"
	Update  Operation = "update"
	Remove  Operation = "remove"
)

const (
	// Command is the command of the administrator process that does the whole list with one approval.
	Command = "apps"

	listLimit   = 90 * time.Second
	searchLimit = 40 * time.Second
	workLimit   = 40 * time.Minute
	mostAtOnce  = 200
	mostFound   = 40
)

var (
	ErrNoManager = errors.New("there is no package manager here that Blackbox knows")
	// A package name can't start with a dash, because the manager would take it for an option.
	properID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+:@~-]{0,199}$`)
	properQ  = regexp.MustCompile(`^[\pL\pN][\pL\pN .,+#_-]{0,79}$`)
)

// Proper says whether this can be a package name.
func Proper(id string) bool { return properID.MatchString(id) }

// manager is one package manager.
type manager interface {
	name() string
	installed(ctx context.Context) ([]App, error)
	search(ctx context.Context, text string) ([]App, error)
	// run does one thing to one package. An empty identifier with Update means the whole system.
	run(ctx context.Context, operation Operation, app App) error
	// whole means that only everything at once may be updated.
	whole() bool
}

// Managers returns the names of the managers that work here.
func Managers() []string {
	names := []string{}
	for _, manager := range managers() {
		names = append(names, manager.name())
	}
	return names
}

// List returns installed programs from all managers.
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

// Search asks the manager for programs matching the text.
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

// best puts first those whose name really matches. Managers search descriptions too.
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

// pick chooses the manager by the program's source.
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

// Trust switches the administrator process to programs from system folders.
func Trust() { trusted = true }

// Do does one thing and waits until it ends.
func Do(operation Operation, app App) error {
	ctx, cancel := context.WithTimeout(context.Background(), workLimit)
	defer cancel()
	return do(ctx, operation, app)
}

// Parse reads what App.String wrote.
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
