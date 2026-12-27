package web

import (
	"net/http"
	"os"
	"runtime"
	"strconv"
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/eventlog"
	"blackbox/internal/graphics"
	"blackbox/internal/inventory"
	"blackbox/internal/language"
	"blackbox/internal/meter"
	"blackbox/internal/record"
	"blackbox/internal/sensors"
)

const (
	maxLogDays = 30
	logLife    = time.Minute
)

// Answers to questions about the computer. None of them changes anything.

func (s *Server) now(w http.ResponseWriter, _ *http.Request) {
	sample, cpu, memory := s.box.Now()
	gpu := int(sample.GPU)
	if sample.GPU == record.NoGPU {
		gpu = -1
	}
	name, _ := os.Hostname()
	reply(w, map[string]any{
		"time": sample.Time, "cpu": sample.CPU, "mem": sample.Mem, "disk": sample.Disk, "gpu": gpu, "gpuTemp": sample.GPUTemp,
		"procs": append([]record.Proc{}, sample.Procs...), "selfCpu": cpu, "selfMem": memory, "computer": name,
		"system": runtime.GOOS, "version": s.desk.Version, "autostart": s.desk.Autostart(), "interval": s.desk.Settings.Get().Interval,
	}, nil)
}

func (s *Server) tape(w http.ResponseWriter, r *http.Request) {
	from, to, ok := span(w, r)
	count, err := strconv.Atoi(r.URL.Query().Get("count"))
	if !ok {
		return
	}
	if err != nil || count < 1 || count > maxBuckets {
		http.Error(w, "invalid range", http.StatusBadRequest)
		return
	}
	tape, err := s.box.Tape(from, to, count)
	reply(w, tape, err)
}

func (s *Server) moment(w http.ResponseWriter, r *http.Request) {
	if from, to, ok := span(w, r); ok {
		moment, err := s.box.Moment(from, to)
		reply(w, moment, err)
	}
}

// replay gives the samples around an event one by one, for playing them on the diagram.
func (s *Server) replay(w http.ResponseWriter, r *http.Request) {
	from, to, ok := span(w, r) // the event itself, which can last a while
	if !ok {
		return
	}
	seconds, err := strconv.Atoi(r.URL.Query().Get("seconds"))
	if err != nil || seconds < 1 || seconds > maxReplay {
		http.Error(w, "invalid range", http.StatusBadRequest)
		return
	}
	replay, err := s.box.Replay(from, to, time.Duration(seconds)*time.Second)
	reply(w, replay, err)
}

func (s *Server) load(w http.ResponseWriter, r *http.Request) {
	if from, to, ok := span(w, r); ok {
		usage, err := s.box.Load(from, to)
		reply(w, usage, err)
	}
}

func (s *Server) issues(w http.ResponseWriter, r *http.Request) {
	from, to, ok := span(w, r)
	if !ok {
		return
	}
	diagnosis, err := s.box.Diagnose(time.UnixMilli(from), time.UnixMilli(to))
	reply(w, map[string]any{
		"areas": diagnose.Areas, "diagnosis": diagnosis, "volumes": append([]meter.Volume{}, meter.Volumes()...),
	}, err)
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	from, to, ok := span(w, r)
	if !ok {
		return
	}
	text, found, err := s.box.Report(r.URL.Query().Get("id"), time.UnixMilli(from), time.UnixMilli(to))
	if err == nil && !found {
		http.Error(w, "This issue is no longer on the list.", http.StatusNotFound)
		return
	}
	reply(w, language.Lines(text), err)
}

func (s *Server) changes(w http.ResponseWriter, r *http.Request) {
	if from, to, ok := span(w, r); ok {
		comparison, err := s.box.Compare(time.UnixMilli(from), time.UnixMilli(to))
		reply(w, comparison, err)
	}
}

func (s *Server) state(w http.ResponseWriter, _ *http.Request) {
	reply(w, map[string]any{"categories": inventory.Categories, "snapshot": s.box.Inventory(), "cards": graphics.Names()}, nil)
}

// sensors gives the sensors with history from the last hours. `live` is those that answer now.
func (s *Server) sensors(w http.ResponseWriter, r *http.Request) {
	from, to, ok := span(w, r)
	if !ok {
		return
	}
	tracks, err := s.box.Tracks(from, to)
	readings, source, at := s.box.Sensors()
	live := map[string]float64{}
	for _, reading := range readings {
		live[reading.ID()] = reading.Value
	}
	reply(w, map[string]any{
		"tracks": tracks, "live": live, "source": source, "time": at.UnixMilli(), "native": sensors.HasBoard,
		"on": s.desk.Settings.Get().Sensors, "outside": s.desk.Settings.Get().Outside,
	}, err)
}

// parts gives only the current readings, for the diagram in Overview.
func (s *Server) parts(w http.ResponseWriter, _ *http.Request) {
	readings, source, _ := s.box.Sensors()
	reply(w, map[string]any{"readings": append([]sensors.Reading{}, readings...), "source": source}, nil)
}

func (s *Server) slowdown(w http.ResponseWriter, _ *http.Request) {
	verdict, err := s.box.Slowdown()
	reply(w, verdict, err)
}

func (s *Server) slowTimes(w http.ResponseWriter, r *http.Request) {
	if from, to, ok := span(w, r); ok {
		episodes, err := s.box.SlowTimes(time.UnixMilli(from), time.UnixMilli(to))
		reply(w, episodes, err)
	}
}

// eventLog reads the whole system log. It takes up to a dozen or so seconds, so the result stays in memory for a moment.
func (s *Server) eventLog(w http.ResponseWriter, r *http.Request) {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days < 1 || days > maxLogDays {
		http.Error(w, "invalid range", http.StatusBadRequest)
		return
	}
	if !s.desk.Settings.Get().EventLog {
		reply(w, map[string]any{"off": true, "groups": []eventlog.Group{}}, nil)
		return
	}
	s.logMutex.Lock()
	defer s.logMutex.Unlock()
	if s.logDays != days || time.Since(s.logRead) > logLife {
		groups, cut, err := eventlog.Read(time.Now().AddDate(0, 0, -days))
		if err != nil {
			reply(w, nil, err)
			return
		}
		s.logGroups, s.logCut, s.logDays, s.logRead = groups, cut, days, time.Now()
	}
	reply(w, map[string]any{"off": false, "groups": s.logGroups, "cut": s.logCut}, nil)
}
