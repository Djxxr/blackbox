package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"blackbox/internal/drivers"
)

const longRollback = 10 * time.Minute

// Going back to the previous driver, but only the one Blackbox itself offered next to an issue.

func (s *Server) rollback(w http.ResponseWriter, _ *http.Request) {
	s.back.mutex.Lock()
	running, failure, token, quiet := s.back.running, s.back.failure, s.back.token, time.Since(s.back.pulse)
	s.back.mutex.Unlock()
	if running && quiet > longRollback {
		running, failure = false, "Windows didn't say how it ended. Check the driver version in Device Manager."
		s.back.end(token, failure)
	}
	reply(w, map[string]any{"running": running, "failure": failure}, nil)
}

func (s *Server) startRollback(w http.ResponseWriter, r *http.Request) {
	var wanted struct {
		Issue  string `json:"issue"`
		Device string `json:"device"`
		Forget bool   `json:"forget"`
	}
	if !read(w, r, &wanted) {
		return
	}
	if wanted.Forget {
		reply(w, true, s.box.ForgetRollback(wanted.Issue))
		return
	}
	issue, err := s.box.CanRollback(wanted.Issue, wanted.Device)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	token := s.back.begin("driver")
	if token == "" {
		http.Error(w, "Another driver is being changed right now.", http.StatusConflict)
		return
	}
	s.mutex.Lock()
	s.backIssue = issue
	s.mutex.Unlock()
	go s.elevate(&s.back, token, drivers.Command, strconv.Itoa(s.Port), token, drivers.Pack(wanted.Device))
	reply(w, true, nil)
}

func (s *Server) receiveRollback(w http.ResponseWriter, r *http.Request) {
	var result drivers.Result
	token := r.Header.Get(deepHeader)
	if !s.back.touch(token) || json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequest)).Decode(&result) != nil {
		http.Error(w, "no access", http.StatusForbidden)
		return
	}
	var err error
	if result.Failure == "" && result.Device != "" {
		s.mutex.Lock()
		issue := s.backIssue
		s.mutex.Unlock()
		err = s.box.KeepRollback(issue, result)
	}
	if result.Device != "" { // the first message is only a sign that the approval was given
		s.back.end(token, result.Failure)
	}
	reply(w, true, err)
}

// RunRollback runs in the administrator process.
func RunRollback(port int, token, device string) error {
	name, err := drivers.Unpack(device)
	if err != nil {
		return err
	}
	if err := hand(port, token, "driver", drivers.Result{}); err != nil { // without the right token nothing begins
		return err
	}
	return hand(port, token, "driver", drivers.Rollback(name))
}
