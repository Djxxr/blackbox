package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"blackbox/internal/apps"
	"blackbox/internal/boost"
	"blackbox/internal/cooling"
	"blackbox/internal/fresh"
	"blackbox/internal/optimize"
	"blackbox/internal/shell"
	"blackbox/internal/trash"
	"blackbox/internal/tune"
)

// Apps: installing, updating and removing programs, and carrying the computer through a format.

const (
	maxApps    = 256 << 10
	maxProfile = 4 << 30
	heartbeat  = 20 * time.Second
)

func (s *Server) prepareApps() {
	s.queue.AsAdmin = s.appsAsAdmin
	s.fresh = fresh.OpenRunner(s.desk.Directory, fresh.Work{
		Installed: func() ([]apps.App, error) { list, _, err := s.queue.Apps(true); return list, err },
		Install:   s.installAll,
		Tune:      func(changes []tune.Change) error { return s.desk.Tuning.Apply(changes) },
		Items:     tune.Items,
		Startup: func() map[string]fresh.Autostart {
			found := map[string]fresh.Autostart{}
			for _, item := range optimize.Startup() {
				found[item.Name] = fresh.Autostart{ID: item.ID, On: item.Enabled}
			}
			return found
		},
		Switch: optimize.SetStartup,
		Own:    s.adopt,
		Trash:  trash.Put,
	})
}

// Resume finishes a restore interrupted by a restart.
func (s *Server) Resume() { s.fresh.Resume() }

func (s *Server) apps(w http.ResponseWriter, r *http.Request) {
	list, at, err := s.queue.Apps(r.URL.Query().Has("again"))
	failure := ""
	if err != nil {
		failure = err.Error()
	}
	reply(w, map[string]any{"apps": append([]apps.App{}, list...), "at": at, "failure": failure, "managers": append([]string{}, apps.Managers()...)}, nil)
}

func (s *Server) appQueue(w http.ResponseWriter, _ *http.Request) {
	reply(w, map[string]any{"tasks": s.queue.Tasks(), "busy": s.queue.Busy()}, nil)
}

func (s *Server) searchApps(w http.ResponseWriter, r *http.Request) {
	var text string
	if read(w, r, &text) {
		found, err := apps.Search(text)
		reply(w, append([]apps.App{}, found...), err)
	}
}

func (s *Server) changeApps(w http.ResponseWriter, r *http.Request) {
	var change struct {
		Operation apps.Operation `json:"operation"`
		Apps      []apps.App     `json:"apps"`
		Once      bool           `json:"once"`
	}
	if !readUpTo(w, r, maxApps, &change) {
		return
	}
	if !slices.Contains([]apps.Operation{apps.Install, apps.Update, apps.Remove}, change.Operation) {
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}
	if s.fresh.State().Running {
		http.Error(w, "Let the restore from Fresh install finish first.", http.StatusConflict)
		return
	}
	if change.Operation == apps.Remove { // the window doesn't know the folders, and without them we don't know what was left
		list, _, err := s.queue.Apps(false)
		if err != nil {
			reply(w, nil, err)
			return
		}
		for i, app := range change.Apps {
			at := slices.IndexFunc(list, func(one apps.App) bool { return one.ID == app.ID && one.Source == app.Source })
			if at < 0 || list[at].System {
				http.Error(w, "This program can't be removed from here.", http.StatusBadRequest)
				return
			}
			change.Apps[i] = list[at]
		}
	}
	reply(w, true, s.queue.Start(change.Operation, change.Apps, change.Once))
}

func (s *Server) stopApps(w http.ResponseWriter, _ *http.Request) {
	s.queue.Stop()
	reply(w, true, nil)
}

func (s *Server) cleanApps(w http.ResponseWriter, r *http.Request) {
	var paths []string
	if readUpTo(w, r, maxApps, &paths) {
		reply(w, true, s.queue.Clean(paths))
	}
}

// report is a message from the administrator process. Number -1 means that it has finished, and -2 is just a sign of life.
type report struct {
	Index   int         `json:"index"`
	Status  apps.Status `json:"status"`
	Problem string      `json:"problem"`
}

var hearing struct { // who listens to messages; at most one such process works at a time
	sync.Mutex
	tell func(report) bool
}

func (s *Server) appsAsAdmin(ctx context.Context, operation apps.Operation, list []apps.App, tell func(int, apps.Status, string)) error {
	token := s.batch.begin(string(operation))
	if token == "" {
		return errors.New("the previous administrator job is still running")
	}
	ended := make(chan struct{})
	hearing.Lock()
	hearing.tell = func(news report) bool {
		if news.Index >= 0 {
			tell(news.Index, news.Status, news.Problem)
		} else if news.Index == -1 {
			close(ended)
		}
		return ctx.Err() == nil
	}
	hearing.Unlock()
	arguments := []string{apps.Command, strconv.Itoa(s.Port), token, string(operation)}
	for _, app := range list {
		arguments = append(arguments, app.String())
	}
	launched := make(chan error, 1)
	go func() { launched <- s.desk.Elevate(arguments...) }()
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ended:
			return nil
		case err := <-launched:
			if err != nil {
				s.batch.end(token, "")
				if !errors.Is(err, shell.ErrDeclined) {
					log.Print("apps: ", err)
				}
				return err
			}
			s.batch.touch(token) // the approval is there, from now on signs of life count
			launched = nil
		case <-ticker.C:
			if launched == nil && s.batch.quiet() > silence {
				s.batch.end(token, "")
				return errors.New("the administrator process disappeared before it finished")
			}
		}
	}
}

func (j *job) touch(token string) bool {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	if !j.running || !same(token, j.token) {
		return false
	}
	j.pulse = time.Now()
	return true
}

func (j *job) quiet() time.Duration {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	return time.Since(j.pulse)
}

func (s *Server) receiveApp(w http.ResponseWriter, r *http.Request) {
	var news report
	if !read(w, r, &news) {
		return
	}
	token := r.Header.Get(deepHeader)
	if news.Index == -1 && !s.batch.end(token, "") || news.Index != -1 && !s.batch.touch(token) {
		http.Error(w, "no access", http.StatusForbidden)
		return
	}
	hearing.Lock()
	defer hearing.Unlock()
	if !hearing.tell(news) {
		http.Error(w, "stopped", http.StatusGone)
		return
	}
	reply(w, true, nil)
}

// RunApps runs in the administrator process: it does everything in order and reports on each program.
func RunApps(port int, token, operation string, names []string) error {
	apps.Trust()
	var list []apps.App
	for _, name := range names {
		app, err := apps.Parse(name)
		if err != nil {
			return err
		}
		list = append(list, app)
	}
	if !slices.Contains([]apps.Operation{apps.Install, apps.Update, apps.Remove}, apps.Operation(operation)) {
		return errors.New("unknown action")
	}
	tell := func(index int, status apps.Status, problem string) error {
		return hand(port, token, "apps", report{index, status, problem})
	}
	for i, app := range list {
		if err := tell(i, apps.Working, ""); err != nil { // a wrong token, or the user stopped the queue
			break
		}
		done := make(chan error, 1)
		go func() { done <- apps.Do(apps.Operation(operation), app) }()
		var err error
		for working := true; working; {
			select {
			case err = <-done:
				working = false
			case <-time.After(heartbeat):
				tell(-2, "", "")
			}
		}
		if err != nil {
			tell(i, apps.Failed, err.Error())
		} else {
			tell(i, apps.Done, "")
		}
	}
	return tell(-1, "", "")
}

// installAll does the programs from the plan with the same queue that is visible in Apps.
func (s *Server) installAll(list []apps.App, tell func(string, apps.Status, string)) error {
	finished := make(chan struct{})
	s.queue.Report = func(task apps.Task) { tell(task.App.String(), task.Status, task.Problem) }
	s.queue.Finished = func([]apps.Task) { close(finished) }
	defer func() { s.queue.Report, s.queue.Finished = nil, nil }()
	if err := s.queue.Start(apps.Install, list, true); err != nil {
		return err
	}
	<-finished
	return nil
}

// adopt takes Blackbox's settings from a profile. Both stores reject values out of range themselves.
func (s *Server) adopt(name string, content json.RawMessage) error {
	switch name {
	case "settings":
		before := s.desk.Settings.Get()
		after := before
		if err := json.Unmarshal(content, &after); err != nil {
			return errors.New("the entry in the profile is damaged")
		}
		after.Setup, after.Offered = before.Setup, before.Offered
		after.Network = before.Network // only this goes out to the internet, so it always needs a separate approval
		if err := s.desk.Settings.Set(after); err != nil {
			return err
		}
		s.box.Apply(before, after)
		return nil
	case "cooling":
		var config cooling.Config
		if err := json.Unmarshal(content, &config); err != nil {
			return errors.New("the entry in the profile is damaged")
		}
		config.On = false // the first write to the hardware needs a click on Enable
		_, err := cooling.Send(config)
		if errors.Is(err, cooling.ErrMissing) {
			return errors.New("install fan control in Hardware, Cooling first, then try again")
		}
		return err
	case "boost":
		var config boost.Config
		if err := json.Unmarshal(content, &config); err != nil {
			return errors.New("the entry in the profile is damaged")
		}
		return s.desk.Boost.Set(config)
	}
	return errors.New("this version of Blackbox doesn't know this")
}

// packing is saving a profile, which goes on in the background.
type packing struct {
	mutex   sync.Mutex
	Running bool         `json:"running"`
	Now     string       `json:"now"`
	Path    string       `json:"path"`
	Failure string       `json:"failure"`
	Size    int64        `json:"size"`
	Skipped []fresh.Skip `json:"skipped"`
	Apps    int          `json:"apps"`
	Files   int          `json:"files"`
}

func (s *Server) readFresh(w http.ResponseWriter, _ *http.Request) {
	s.packing.mutex.Lock()
	pack := map[string]any{"running": s.packing.Running, "now": s.packing.Now, "path": s.packing.Path, "failure": s.packing.Failure,
		"size": s.packing.Size, "skipped": append([]fresh.Skip{}, s.packing.Skipped...), "apps": s.packing.Apps, "files": s.packing.Files}
	s.packing.mutex.Unlock()
	reply(w, map[string]any{
		"state": s.fresh.State(), "sets": fresh.Sets(apps.Managers()), "folders": fresh.Suggest(), "targets": fresh.Targets(), "found": fresh.Find(), "save": pack,
		"autostart": s.desk.Autostart(),
	}, nil)
}

func (s *Server) saveFresh(w http.ResponseWriter, r *http.Request) {
	var choice struct {
		Target  string   `json:"target"`
		Folders []string `json:"folders"`
		Apps    bool     `json:"apps"`
		Tuning  bool     `json:"tuning"`
		Startup bool     `json:"startup"`
		Own     bool     `json:"own"`
	}
	if !readUpTo(w, r, maxApps, &choice) {
		return
	}
	at := slices.IndexFunc(fresh.Targets(), func(target fresh.Target) bool { return target.Path == choice.Target })
	if at < 0 {
		http.Error(w, "This place is gone. Connect the drive again.", http.StatusBadRequest)
		return
	}
	s.packing.mutex.Lock()
	defer s.packing.mutex.Unlock()
	if s.packing.Running {
		http.Error(w, "Saving is already in progress.", http.StatusConflict)
		return
	}
	s.packing.Running, s.packing.Now, s.packing.Path, s.packing.Failure, s.packing.Skipped = true, "list of programs", "", "", nil
	go func() {
		profile := fresh.Profile{Apps: []apps.App{}, Startup: []fresh.Entry{}, Settings: map[string]json.RawMessage{}}
		var err error
		if choice.Apps {
			var list []apps.App
			if list, _, err = s.queue.Apps(true); err == nil {
				for _, app := range list {
					if !app.System && app.Source != "" && apps.Proper(app.ID) {
						profile.Apps = append(profile.Apps, app)
					}
				}
			}
		}
		if choice.Tuning {
			profile.Tuning = fresh.Settings(tune.Items())
		}
		if choice.Startup {
			for _, item := range optimize.Startup() {
				profile.Startup = append(profile.Startup, fresh.Entry{Name: item.Name, On: item.Enabled})
			}
		}
		if choice.Own {
			profile.Settings["settings"], _ = json.Marshal(s.desk.Settings.Get())
			profile.Settings["boost"], _ = json.Marshal(s.desk.Boost.Config())
			if state, err := cooling.Ask(); err == nil {
				profile.Settings["cooling"], _ = json.Marshal(state.Config)
			}
		}
		path := filepath.Join(choice.Target, fresh.FileName())
		var skipped []fresh.Skip
		if err == nil {
			profile, skipped, err = fresh.Save(path, profile, choice.Folders, func(now string) {
				s.packing.mutex.Lock()
				s.packing.Now = now
				s.packing.mutex.Unlock()
			})
		}
		s.packing.mutex.Lock()
		defer s.packing.mutex.Unlock()
		s.packing.Running, s.packing.Skipped, s.packing.Apps, s.packing.Files = false, skipped, len(profile.Apps), 0
		if err != nil {
			s.packing.Failure = err.Error()
			return
		}
		for _, folder := range profile.Folders {
			s.packing.Files += folder.Files
		}
		s.packing.Path = path
		if info, err := os.Stat(path); err == nil {
			s.packing.Size = info.Size()
		}
	}()
	reply(w, true, nil)
}

func (s *Server) loadFresh(w http.ResponseWriter, r *http.Request) {
	var path string
	if !read(w, r, &path) {
		return
	}
	if !strings.HasSuffix(path, fresh.Extension) || !filepath.IsAbs(path) {
		http.Error(w, "This isn't a profile file.", http.StatusBadRequest)
		return
	}
	err := s.fresh.Load(path)
	reply(w, s.fresh.State(), err)
}

// uploadFresh takes a file chosen in the window. The browser doesn't reveal where it is, so it has to be copied.
func (s *Server) uploadFresh(w http.ResponseWriter, r *http.Request) {
	if s.fresh.State().Running {
		http.Error(w, "The previous plan is still running.", http.StatusConflict)
		return
	}
	path := filepath.Join(s.desk.Directory, "wczytany"+fresh.Extension)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err == nil {
		_, err = io.Copy(file, http.MaxBytesReader(w, r.Body, maxProfile))
		err = errors.Join(err, file.Close())
	}
	if err == nil {
		err = s.fresh.Load(path)
	}
	reply(w, s.fresh.State(), err)
}

func (s *Server) pickFresh(w http.ResponseWriter, r *http.Request) {
	var chosen []apps.App
	if readUpTo(w, r, maxApps, &chosen) {
		if len(chosen) == 0 { // an empty choice closes a finished plan
			reply(w, true, s.fresh.Forget())
			return
		}
		for _, app := range chosen {
			if !apps.Proper(app.ID) {
				http.Error(w, "This isn't a package name.", http.StatusBadRequest)
				return
			}
		}
		reply(w, true, s.fresh.Pick(chosen))
	}
}

func (s *Server) startFresh(w http.ResponseWriter, r *http.Request) {
	var start struct {
		Steps  []int `json:"steps"`
		Finish bool  `json:"finish"` // turn on autostart, so as to finish after a restart without opening the window
	}
	if !readUpTo(w, r, maxApps, &start) {
		return
	}
	if s.queue.Busy() {
		http.Error(w, "Let the work in Apps finish first.", http.StatusConflict)
		return
	}
	if start.Finish && !s.desk.Autostart() {
		if err := s.desk.SetAutostart(true); err != nil {
			reply(w, nil, err)
			return
		}
	}
	reply(w, true, s.fresh.Start(start.Steps))
}

func (s *Server) stopFresh(w http.ResponseWriter, _ *http.Request) {
	s.fresh.Stop()
	s.queue.Stop()
	reply(w, true, nil)
}
