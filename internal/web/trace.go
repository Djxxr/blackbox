package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"blackbox/internal/trace"
)

// Recording a freeze. On Windows the administrator process does it, because a standard account can't see kernel events.

func (s *Server) freeze(w http.ResponseWriter, _ *http.Request) {
	s.hunt.mutex.Lock()
	running, percent, failure, token := s.hunt.running, s.hunt.percent, s.hunt.failure, s.hunt.token
	quiet := time.Since(s.hunt.pulse)
	s.hunt.mutex.Unlock()
	if running && quiet > silence {
		failure, running = "The recording disappeared before it finished. You can start it again.", false
		s.hunt.end(token, failure)
	}
	reply(w, map[string]any{"running": running, "percent": percent, "failure": failure, "minutes": trace.Minutes, "admin": trace.NeedsAdmin, "report": s.box.Trace(), "watch": s.watchState()}, nil)
}

// watchState describes catching freezes by itself.
func (s *Server) watchState() any {
	if s.box.Watch == nil {
		return nil
	}
	caught := s.box.Caught()
	return map[string]any{"state": s.box.Watch.State(), "caught": len(caught)}
}

func (s *Server) watchFreezes(w http.ResponseWriter, r *http.Request) {
	var on bool
	if !read(w, r, &on) {
		return
	}
	choices := s.desk.Settings.Get()
	choices.Freezes = on
	err := s.desk.Settings.Set(choices)
	if err == nil {
		err = s.box.Watch.Set(on)
	}
	reply(w, s.watchState(), err)
}

func (s *Server) startFreeze(w http.ResponseWriter, r *http.Request) {
	var minutes int
	if !read(w, r, &minutes) {
		return
	}
	if minutes == 0 {
		s.huntMutex.Lock()
		if s.huntStop != nil {
			close(s.huntStop)
			s.huntStop = nil
		}
		s.huntMutex.Unlock()
		reply(w, true, nil)
		return
	}
	if !slices.Contains(trace.Minutes, minutes) {
		http.Error(w, "invalid length", http.StatusBadRequest)
		return
	}
	token := s.hunt.begin("trace")
	if token == "" {
		http.Error(w, "A recording is already running.", http.StatusConflict)
		return
	}
	stop := make(chan struct{})
	s.huntMutex.Lock()
	s.huntStop = stop
	s.huntMutex.Unlock()
	if trace.NeedsAdmin {
		go s.elevate(&s.hunt, token, trace.Command, strconv.Itoa(s.Port), token, strconv.Itoa(minutes))
	} else {
		go func() {
			report, err := trace.Run(time.Duration(minutes)*time.Minute, stop, func(percent int) { s.huntPulse(token, percent) })
			if err != nil {
				s.hunt.end(token, err.Error())
				return
			}
			s.box.KeepTrace(report)
			s.hunt.end(token, "")
		}()
	}
	reply(w, true, nil)
}

// huntPulse takes a sign of life. False tells the recording to end.
func (s *Server) huntPulse(token string, percent int) bool {
	s.hunt.mutex.Lock()
	defer s.hunt.mutex.Unlock()
	if !s.hunt.running || !same(token, s.hunt.token) {
		return false
	}
	s.hunt.pulse, s.hunt.percent = time.Now(), percent
	s.huntMutex.Lock()
	defer s.huntMutex.Unlock()
	return s.huntStop != nil
}

func (s *Server) receiveTracePulse(w http.ResponseWriter, r *http.Request) {
	var percent int
	if read(w, r, &percent) {
		if !s.huntPulse(r.Header.Get(deepHeader), percent) {
			http.Error(w, "stopped", http.StatusGone)
			return
		}
		reply(w, true, nil)
	}
}

func (s *Server) receiveTrace(w http.ResponseWriter, r *http.Request) {
	var result struct {
		Report  trace.Report `json:"report"`
		Failure string       `json:"failure"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReport)).Decode(&result)
	if err != nil || !s.hunt.end(r.Header.Get(deepHeader), result.Failure) {
		http.Error(w, "no access", http.StatusForbidden)
		return
	}
	if result.Failure == "" {
		err = s.box.KeepTrace(result.Report)
	}
	reply(w, true, err)
}

// RunTrace runs in the administrator process.
func RunTrace(port int, token string, minutes int) error {
	if !slices.Contains(trace.Minutes, minutes) {
		return http.ErrNotSupported
	}
	if err := hand(port, token, "trace/pulse", 0); err != nil {
		return err
	}
	stop, stopped := make(chan struct{}), false
	pulses := make(chan int, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for percent := range pulses {
			if hand(port, token, "trace/pulse", percent) != nil && !stopped {
				stopped = true
				close(stop)
			}
		}
	}()
	report, err := trace.Run(time.Duration(minutes)*time.Minute, stop, func(percent int) {
		select {
		case pulses <- percent:
		default:
		}
	})
	result := map[string]any{"report": report, "failure": ""}
	if err != nil {
		result["failure"] = err.Error()
	}
	return hand(port, token, "trace", result)
}
