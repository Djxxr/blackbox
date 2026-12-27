package web

import (
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"blackbox/internal/boost"
	"blackbox/internal/box"
	"blackbox/internal/maintain"
	"blackbox/internal/meter"
	"blackbox/internal/process"
	"blackbox/internal/tune"
)

// Optimize: settings with undo, programs, Game boost and repair tools.

const (
	silence     = 90 * time.Second // this long without a sign of life means that someone closed the process
	mostChanges = 40
	shownGroups = 60
)

func (s *Server) check(w http.ResponseWriter, _ *http.Request) {
	findings, err := s.box.Check()
	reply(w, append([]tune.Finding{}, findings...), err)
}

func (s *Server) tuning(w http.ResponseWriter, _ *http.Request) {
	reply(w, map[string]any{"items": append([]tune.Item{}, tune.Items()...), "history": s.desk.Tuning.History()}, nil)
}

func (s *Server) changeTuning(w http.ResponseWriter, r *http.Request) {
	var changes []tune.Change
	if !read(w, r, &changes) {
		return
	}
	if len(changes) == 0 || len(changes) > mostChanges {
		http.Error(w, "invalid number of changes", http.StatusBadRequest)
		return
	}
	err := s.desk.Tuning.Apply(changes)
	if err != nil {
		reply(w, nil, err)
		return
	}
	s.tuning(w, r)
}

func (s *Server) undoTuning(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if !read(w, r, &ids) {
		return
	}
	if err := s.desk.Tuning.Undo(ids); err != nil {
		reply(w, nil, err)
		return
	}
	s.tuning(w, r)
}

func (s *Server) effect(w http.ResponseWriter, r *http.Request) {
	at, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
	if err != nil {
		http.Error(w, "invalid range", http.StatusBadRequest)
		return
	}
	before, after, ready, err := s.box.Effect(time.UnixMilli(at))
	reply(w, map[string]any{"before": before, "after": after, "ready": ready}, err)
}

type programRow struct {
	meter.Group
	Count     int  `json:"count"`
	Protected bool `json:"protected"`
	Quiet     bool `json:"quiet"`
}

func (s *Server) programs(w http.ResponseWriter, _ *http.Request) {
	groups, err := s.watch.Groups()
	if err != nil {
		reply(w, nil, err)
		return
	}
	// Those that lead any of the columns stay.
	chosen := map[string]bool{}
	for _, by := range []func(meter.Group) uint32{
		func(g meter.Group) uint32 { return uint32(g.CPU) }, func(g meter.Group) uint32 { return g.Mem }, func(g meter.Group) uint32 { return g.Disk },
	} {
		sorted := slices.Clone(groups)
		slices.SortStableFunc(sorted, func(a, b meter.Group) int { return int(by(b)) - int(by(a)) })
		for _, group := range sorted[:min(len(sorted), shownGroups)] {
			chosen[group.Name] = true
		}
	}
	rows := []programRow{}
	for _, group := range groups {
		if chosen[group.Name] {
			protected := process.Protected(group.Name)
			quiet := !protected && process.CanQuiet && len(group.IDs) > 0 && process.IsQuiet(group.IDs[0])
			rows = append(rows, programRow{group, len(group.IDs), protected, quiet})
		}
	}
	reply(w, map[string]any{"programs": rows, "canQuiet": process.CanQuiet}, nil)
}

// changeProgram closes a program or changes its priority. The list of processes is read again,
// so the window gives only a name and can't point to something that is already gone.
func (s *Server) changeProgram(w http.ResponseWriter, r *http.Request) {
	var change struct {
		Name   string `json:"name"`
		Action string `json:"action"`
	}
	if !read(w, r, &change) {
		return
	}
	groups, err := s.watch.Groups()
	if err != nil {
		reply(w, nil, err)
		return
	}
	at := slices.IndexFunc(groups, func(group meter.Group) bool { return group.Name == change.Name })
	if at < 0 {
		reply(w, map[string]int{"left": 0}, nil)
		return
	}
	group := groups[at]
	switch change.Action {
	case "end", "force":
		left, err := process.End(group, change.Action == "force")
		reply(w, map[string]int{"left": left}, err)
	case "quiet", "normal":
		if process.Protected(group.Name) {
			reply(w, nil, process.ErrProtected)
			return
		}
		done, failure := 0, error(nil)
		for _, id := range group.IDs {
			var err error
			if change.Action == "quiet" {
				_, err = process.Quiet(id)
			} else {
				err = process.Normal(id, 0)
			}
			if err == nil {
				done++
			} else {
				failure = err
			}
		}
		if done > 0 { // some processes of one program may be unavailable, and that does no harm
			failure = nil
		}
		reply(w, map[string]int{"left": len(group.IDs) - done}, failure)
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
	}
}

func (s *Server) boost(w http.ResponseWriter, _ *http.Request) {
	games, err := s.box.Games()
	now := time.Now()
	usage, failure := s.box.Load(now.Add(-usageBack).UnixMilli(), now.UnixMilli())
	if err == nil {
		err = failure
	}
	usage = slices.DeleteFunc(append([]box.Usage{}, usage...), func(used box.Usage) bool { return process.Protected(used.Name) })
	reply(w, map[string]any{
		"config": s.desk.Boost.Config(), "active": s.desk.Boost.Active(), "games": games, "usage": usage,
		"canQuiet": process.CanQuiet, "canPlan": slices.ContainsFunc(planOptions(), func(option tune.Option) bool { return option.Value == tune.FastPlan() }),
	}, err)
}

func planOptions() []tune.Option {
	for _, item := range tune.Items() {
		if item.ID == "power" {
			return item.Options
		}
	}
	return nil
}

func (s *Server) changeBoost(w http.ResponseWriter, r *http.Request) {
	var config boost.Config
	if read(w, r, &config) {
		err := s.desk.Boost.Set(config)
		reply(w, s.desk.Boost.Config(), err)
	}
}

// screen opens a system settings screen, but only from the list.
func (s *Server) screen(w http.ResponseWriter, r *http.Request) {
	var address string
	if !read(w, r, &address) {
		return
	}
	if !slices.Contains(tune.SystemScreens(), address) {
		http.Error(w, "unknown screen", http.StatusForbidden)
		return
	}
	reply(w, true, s.desk.OpenScreen(address))
}

func (s *Server) maintenance(w http.ResponseWriter, _ *http.Request) {
	s.care.mutex.Lock()
	running, name, percent, failure, token := s.care.running, s.care.name, s.care.percent, s.care.failure, s.care.token
	quiet := time.Since(s.care.pulse)
	s.care.mutex.Unlock()
	if running && quiet > silence {
		failure, running = "The task disappeared before it finished. You can start it again.", false
		s.care.end(token, failure)
	}
	reply(w, map[string]any{
		"jobs": append([]maintain.Job{}, maintain.Jobs()...), "running": running, "name": name, "percent": percent, "failure": failure,
		"results": s.box.Maintenance(),
	}, nil)
}

func (s *Server) startMaintenance(w http.ResponseWriter, r *http.Request) {
	var id string
	if !read(w, r, &id) {
		return
	}
	if _, known := maintain.Find(id); !known {
		http.Error(w, "unknown task", http.StatusBadRequest)
		return
	}
	token := s.care.begin(id)
	if token == "" {
		http.Error(w, "The previous task is still running.", http.StatusConflict)
		return
	}
	go s.elevate(&s.care, token, maintain.Command, strconv.Itoa(s.Port), token, id)
	reply(w, true, nil)
}

func (s *Server) receivePulse(w http.ResponseWriter, r *http.Request) {
	var percent int
	if !read(w, r, &percent) {
		return
	}
	s.care.mutex.Lock()
	defer s.care.mutex.Unlock()
	if !s.care.running || !same(r.Header.Get(deepHeader), s.care.token) {
		http.Error(w, "no access", http.StatusForbidden)
		return
	}
	s.care.pulse, s.care.percent = time.Now(), percent
	reply(w, true, nil)
}

func (s *Server) receiveMaintenance(w http.ResponseWriter, r *http.Request) {
	if !s.care.end(r.Header.Get(deepHeader), "") {
		http.Error(w, "no access", http.StatusForbidden)
		return
	}
	var result maintain.Result
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReport)).Decode(&result)
	if err == nil {
		err = s.box.KeepMaintenance(result)
	}
	reply(w, true, err)
}

// RunMaintenance runs in the process with administrator rights: it does the task and returns the result.
func RunMaintenance(port int, token, id string) error {
	job, known := maintain.Find(id)
	if !known {
		return http.ErrNotSupported
	}
	// The first sign of life also checks the token before anything begins.
	if err := hand(port, token, "pulse", -1); err != nil {
		return err
	}
	result := job.Run(func(percent int) {
		if err := hand(port, token, "pulse", percent); err != nil {
			log.Print(err)
		}
	})
	return hand(port, token, "maintenance", result)
}
