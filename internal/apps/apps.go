// Package apps installs, updates and removes programs through the system's package manager.
package apps

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

type App struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Available string `json:"available"`
	Source    string `json:"source"`
	Publisher string `json:"publisher"`
	Size      int64  `json:"size"` // bytes, zero when the system doesn't say
	Installed string `json:"installed"`
	System    bool   `json:"system"`

	Location string `json:"-"`
}

type Operation string

const (
	Install Operation = "install"
	Update  Operation = "update"
	Remove  Operation = "remove"
)

const (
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

func Proper(id string) bool { return properID.MatchString(id) }

type manager interface {
	name() string
	installed(ctx context.Context) ([]App, error)
	search(ctx context.Context, text string) ([]App, error)
	run(ctx context.Context, operation Operation, app App) error
	whole() bool
}

func Managers() []string {
	names := []string{}
	for _, manager := range managers() {
		names = append(names, manager.name())
	}
	return names
}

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

func Trust() { trusted = true }

func Do(operation Operation, app App) error {
	ctx, cancel := context.WithTimeout(context.Background(), workLimit)
	defer cancel()
	return do(ctx, operation, app)
}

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
