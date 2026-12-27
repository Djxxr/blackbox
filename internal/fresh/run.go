package fresh

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"blackbox/internal/apps"
	"blackbox/internal/tune"
)

type Kind string

const (
	KindApp     Kind = "app"
	KindTuning  Kind = "tuning"
	KindFolder  Kind = "folder"
	KindStartup Kind = "startup"
	KindOwn     Kind = "own" // ustawienia samego Blackboxa
)

// Step to jedna pozycja planu. Reszta pól opisuje ją dla okna.
type Step struct {
	Kind    Kind        `json:"kind"`
	ID      string      `json:"id"`
	Title   string      `json:"title"`
	Detail  string      `json:"detail"`
	On      bool        `json:"on"`
	Blocked string      `json:"blocked"` // czemu tego tu nie zrobi, puste gdy zrobi
	Status  apps.Status `json:"status"`
	Problem string      `json:"problem"`
}

// State to plan razem z tym, dokąd doszedł. Leży na dysku, żeby restart w połowie niczego nie zgubił.
type State struct {
	Source   string    `json:"source"` // plik profilu, pusty przy zestawie startowym
	Computer string    `json:"computer"`
	Made     time.Time `json:"made"`
	Steps    []Step    `json:"steps"`
	Running  bool      `json:"running"`
	Resumed  bool      `json:"resumed"`
	Ended    time.Time `json:"ended"`
}

// Work to czynności, które robią inne części programu.
type Work struct {
	Installed func() ([]apps.App, error)
	Install   func([]apps.App, func(id string, status apps.Status, problem string)) error // czeka na koniec wszystkich
	Tune      func([]tune.Change) error
	Items     func() []tune.Item
	Startup   func() map[string]Autostart
	Switch    func(id string, on bool) error
	Own       func(name string, content json.RawMessage) error
	Trash     func(path string) error
}

type Autostart struct {
	ID string
	On bool
}

type Runner struct {
	Work Work

	mutex sync.Mutex
	path  string
	state State
	stop  bool
}

const stateFile = "fresh.json"

// OpenRunner czyta przerwany plan, jeśli jakiś jest.
func OpenRunner(directory string, work Work) *Runner {
	runner := &Runner{Work: work, path: filepath.Join(directory, stateFile)}
	if content, err := os.ReadFile(runner.path); err == nil {
		json.Unmarshal(content, &runner.state)
	}
	return runner
}

// Resume kończy to, co przerwał restart. Zgoda padła przy starcie planu, a reszta pozycji się nie zmieniła.
func (r *Runner) Resume() {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if !r.state.Running {
		return
	}
	for i := range r.state.Steps {
		if r.state.Steps[i].Status == apps.Working { // nie wiadomo, czy zdążył, więc jeszcze raz
			r.state.Steps[i].Status = apps.Waiting
		}
	}
	r.state.Resumed, r.stop = true, false
	go r.run()
}

func (r *Runner) State() State {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	state := r.state
	state.Steps = append([]Step{}, r.state.Steps...)
	return state
}

func (r *Runner) save() {
	content, err := json.Marshal(r.state)
	if err == nil && os.WriteFile(r.path+".new", content, 0o600) == nil {
		os.Rename(r.path+".new", r.path)
	}
}

var errRunning = errors.New("the previous plan is still running")

// Load układa plan z pliku i pokazuje go. Niczego jeszcze nie zmienia.
func (r *Runner) Load(path string) error {
	profile, err := Read(path)
	if err != nil {
		return err
	}
	steps, err := r.plan(profile)
	if err != nil {
		return err
	}
	return r.put(State{Source: path, Computer: profile.Computer, Made: profile.Made, Steps: steps})
}

// Pick układa plan z zestawów startowych.
func (r *Runner) Pick(chosen []apps.App) error {
	steps, err := r.appSteps(chosen)
	if err != nil {
		return err
	}
	return r.put(State{Steps: steps})
}

func (r *Runner) put(state State) error {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.state.Running {
		return errRunning
	}
	r.state = state
	r.save()
	return nil
}

func (r *Runner) appSteps(chosen []apps.App) ([]Step, error) {
	installed, err := r.Work.Installed()
	if err != nil {
		return nil, fmt.Errorf("it isn't known what is already here: %w", err)
	}
	managers := apps.Managers()
	steps := []Step{}
	for _, app := range chosen {
		step := Step{Kind: KindApp, ID: app.String(), Title: app.Name, Detail: app.ID, On: true, Status: apps.Waiting}
		switch {
		case !slices.Contains(managers, app.Source):
			step.Blocked = "it isn't in this system's packages, install it manually"
			if app.Source != "" && app.Source != "winget" && app.Source != "msstore" {
				step.Blocked = fmt.Sprintf("the %s package manager is missing here", app.Source)
			}
		case slices.ContainsFunc(installed, func(one apps.App) bool { return strings.EqualFold(one.ID, app.ID) }):
			step.Status, step.On = apps.Done, false
			step.Detail = "already here"
		}
		if step.Title == "" {
			step.Title = app.ID
		}
		step.On = step.On && step.Blocked == ""
		steps = append(steps, step)
	}
	return steps, nil
}

func (r *Runner) plan(profile Profile) ([]Step, error) {
	steps, err := r.appSteps(profile.Apps)
	if err != nil {
		return nil, err
	}
	foreign := ""
	if profile.System != runtime.GOOS {
		foreign = "the profile comes from another system"
	}
	items := map[string]tune.Item{}
	for _, item := range r.Work.Items() {
		items[item.ID] = item
	}
	for _, setting := range profile.Tuning {
		step := Step{Kind: KindTuning, ID: setting.ID + "=" + setting.Value, Title: setting.Title, Detail: setting.Label, Status: apps.Waiting, Blocked: foreign}
		item, known := items[setting.ID]
		at := slices.IndexFunc(item.Options, func(option tune.Option) bool { return option.Value == setting.Value })
		switch {
		case foreign != "":
		case !known || at < 0:
			step.Blocked = "this setting doesn't exist here"
		case item.Current == setting.Value: // nic do zrobienia, więc nie zaśmieca planu
			continue
		default: // opis bierze się z programu, nie z pliku
			step.Title, step.Detail = item.Title, item.Options[at].Label
		}
		step.On = step.Blocked == ""
		steps = append(steps, step)
	}
	for _, folder := range profile.Folders {
		_, name, _ := strings.Cut(folder.Name, ":")
		step := Step{Kind: KindFolder, ID: folder.Place + "|" + folder.Name, Title: name, Status: apps.Waiting,
			Detail: fmt.Sprintf("%d files", folder.Files), Blocked: foreign}
		if foreign == "" {
			clean := folder
			clean.Name = name
			target, err := clean.path()
			if err == nil {
				_, err = locate(target)
			}
			if err != nil {
				step.Blocked = err.Error()
			} else if _, err := os.Lstat(target); err == nil {
				step.Detail += ", the current folder will go to the bin"
			}
		}
		step.On = step.Blocked == ""
		steps = append(steps, step)
	}
	for _, entry := range profile.Startup {
		if entry.On { // programy i tak same się dopisują, a liczy się tylko to, co było wyłączone
			continue
		}
		steps = append(steps, Step{Kind: KindStartup, ID: entry.Name, Title: entry.Name, Detail: "should not start with the system",
			Status: apps.Waiting, Blocked: foreign, On: foreign == ""})
	}
	names := []string{}
	for name := range profile.Settings {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if title := ownTitles[name]; title != "" {
			steps = append(steps, Step{Kind: KindOwn, ID: name, Title: title, Detail: "Blackbox", Status: apps.Waiting, On: true})
		}
	}
	return steps, nil
}

var ownTitles = map[string]string{"settings": "Blackbox settings", "boost": "Game boost", "cooling": "Fan curves"}

// Start wykonuje zaznaczone pozycje. Numery odnoszą się do planu, który okno właśnie pokazało.
func (r *Runner) Start(chosen []int) error {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.state.Running {
		return errRunning
	}
	any := false
	for i := range r.state.Steps {
		step := &r.state.Steps[i]
		step.On = slices.Contains(chosen, i) && step.Blocked == "" && step.Status != apps.Done
		if step.On {
			step.Status, step.Problem, any = apps.Waiting, "", true
		}
	}
	if !any {
		return errors.New("nothing is ticked")
	}
	r.state.Running, r.state.Resumed, r.stop = true, false, false
	r.state.Ended = time.Time{}
	r.save()
	go r.run()
	return nil
}

// Stop kończy na bieżącej pozycji.
func (r *Runner) Stop() {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.stop = true
}

// Forget usuwa skończony plan z okna.
func (r *Runner) Forget() error { return r.put(State{}) }

func (r *Runner) set(i int, status apps.Status, problem string) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.state.Steps[i].Status, r.state.Steps[i].Problem = status, problem
	r.save()
}

func (r *Runner) stopped() bool {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	return r.stop
}

func (r *Runner) waiting(kind Kind) []int {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	var found []int
	for i, step := range r.state.Steps {
		if step.Kind == kind && step.On && step.Status == apps.Waiting && !r.stop {
			found = append(found, i)
		}
	}
	return found
}

func (r *Runner) run() {
	state := r.State()
	each := func(kind Kind, do func(Step) error) {
		for _, i := range r.waiting(kind) {
			if r.stopped() {
				return
			}
			r.set(i, apps.Working, "")
			if err := do(state.Steps[i]); err != nil {
				r.set(i, apps.Failed, err.Error())
			} else {
				r.set(i, apps.Done, "")
			}
		}
	}

	if waiting := r.waiting(KindApp); len(waiting) > 0 {
		var list []apps.App
		places := map[string]int{}
		for _, i := range waiting {
			if app, err := apps.Parse(state.Steps[i].ID); err == nil {
				app.Name = state.Steps[i].Title
				list = append(list, app)
				places[app.String()] = i
			} else {
				r.set(i, apps.Failed, err.Error())
			}
		}
		if len(list) > 0 {
			err := r.Work.Install(list, func(id string, status apps.Status, problem string) {
				if i, known := places[id]; known {
					r.set(i, status, problem)
				}
			})
			if err != nil {
				for _, i := range r.waiting(KindApp) {
					r.set(i, apps.Failed, err.Error())
				}
			}
		}
	}

	if waiting := r.waiting(KindTuning); len(waiting) > 0 { // razem, żeby zgoda administratora padła raz
		var changes []tune.Change
		for _, i := range waiting {
			r.set(i, apps.Working, "")
			if change, err := tune.Parse(state.Steps[i].ID); err == nil {
				changes = append(changes, change)
			}
		}
		err := r.Work.Tune(changes)
		now := map[string]string{}
		for _, item := range r.Work.Items() { // liczy się to, co naprawdę weszło
			now[item.ID] = item.Current
		}
		for _, i := range waiting {
			id, value, _ := strings.Cut(state.Steps[i].ID, "=")
			switch {
			case now[id] == value:
				r.set(i, apps.Done, "")
			case err != nil:
				r.set(i, apps.Failed, err.Error())
			default:
				r.set(i, apps.Failed, "the system didn't accept the change")
			}
		}
	}

	var profile Profile
	var broken error
	if state.Source != "" {
		profile, broken = Read(state.Source)
	}
	each(KindFolder, func(step Step) error {
		if broken != nil {
			return broken
		}
		for _, folder := range profile.Folders {
			if folder.Place+"|"+folder.Name == step.ID {
				return unpack(state.Source, folder, r.Work.Trash)
			}
		}
		return errors.New("this folder is no longer in the file")
	})
	each(KindStartup, func(step Step) error {
		entry, known := r.Work.Startup()[step.ID]
		if !known || !entry.On {
			return nil // nie startuje, czyli jest tak, jak miało być
		}
		return r.Work.Switch(entry.ID, false)
	})
	each(KindOwn, func(step Step) error {
		if broken != nil {
			return broken
		}
		return r.Work.Own(step.ID, profile.Settings[step.ID])
	})

	r.mutex.Lock()
	defer r.mutex.Unlock()
	for i := range r.state.Steps {
		if step := &r.state.Steps[i]; step.On && (step.Status == apps.Waiting || step.Status == apps.Working) {
			step.Status = apps.Skipped
		}
	}
	r.state.Running, r.state.Ended = false, time.Now()
	r.save()
}
