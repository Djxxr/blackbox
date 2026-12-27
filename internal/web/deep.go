package web

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/shell"
)

// A Deep scan is done by a separate process with administrator rights. It knows only the port and a one-time token,
// and returns the result the same local way, so it writes no file as administrator.

const (
	deepLimit  = 3 * time.Minute
	maxReport  = 4 << 20
	deepHeader = "X-Blackbox-Token"
)

// job is the work of a separate process with administrator rights. The token is valid only for this one job.
type job struct {
	mutex   sync.Mutex
	token   string
	running bool
	failure string
	pulse   time.Time // the last sign of life
	percent int
	name    string
}

// begin starts a job, or returns an empty token when the previous one is still going on.
func (j *job) begin(name string) string {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	if j.running {
		return ""
	}
	j.token, j.running, j.failure, j.pulse, j.percent, j.name = rand.Text(), true, "", time.Now(), -1, name
	return j.token
}

// end ends the job with the given token. A late message about an earlier one changes nothing any more.
func (j *job) end(token, failure string) bool {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	if token == "" || !j.running || !same(token, j.token) {
		return false
	}
	j.token, j.running, j.failure = "", false, failure
	return true
}

func (s *Server) elevate(work *job, token string, arguments ...string) bool {
	err := s.desk.Elevate(arguments...)
	if err == nil {
		return true
	}
	if !errors.Is(err, shell.ErrDeclined) {
		log.Printf("%s: %v", arguments[0], err)
	}
	work.end(token, err.Error())
	return false
}

func (s *Server) deep(w http.ResponseWriter, _ *http.Request) {
	s.scan.mutex.Lock()
	defer s.scan.mutex.Unlock()
	reply(w, map[string]any{"running": s.scan.running, "failure": s.scan.failure, "report": s.box.Deep()}, nil)
}

func (s *Server) startDeep(w http.ResponseWriter, _ *http.Request) {
	choices := s.desk.Settings.Get()
	var sources []string
	for source, on := range map[deep.Source]bool{deep.Smart: choices.Smart, deep.Dumps: choices.Dumps, deep.Boot: choices.Boot} {
		if on {
			sources = append(sources, string(source))
		}
	}
	if len(sources) == 0 {
		http.Error(w, "Turn on at least one source first.", http.StatusBadRequest)
		return
	}
	s.scanAsAdmin(sources)
	reply(w, true, nil)
}

// readAllDisks reads only the disks, with one approval and without going to Settings.
func (s *Server) readAllDisks(w http.ResponseWriter, _ *http.Request) {
	s.scanAsAdmin([]string{string(deep.Smart)})
	reply(w, true, nil)
}

func (s *Server) scanAsAdmin(sources []string) {
	if token := s.scan.begin("deep"); token != "" {
		go func() {
			if s.elevate(&s.scan, token, "deep", strconv.Itoa(s.Port), token, strings.Join(sources, ",")) {
				time.Sleep(deepLimit)
				s.scan.end(token, "The reading took too long and was stopped.")
			}
		}()
	}
}

func (s *Server) receiveDeep(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get(deepHeader)
	if !s.scan.touch(token) {
		http.Error(w, "no access", http.StatusForbidden)
		return
	}
	var report deep.Report
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReport)).Decode(&report)
	if err == nil {
		err = s.box.KeepDeep(report)
	}
	failure := ""
	if err != nil {
		failure = err.Error()
	}
	s.scan.end(token, failure) // only now, so that the window sees the end together with the result
	reply(w, true, err)
}

// SendDeep runs on the other side, in the process with administrator rights: it reads and returns the result.
func SendDeep(port int, token string, names []string) error {
	var sources []deep.Source
	for _, name := range names {
		sources = append(sources, deep.Source(name))
	}
	return hand(port, token, "deep", deep.Collect(sources))
}

// hand hands something to the running Blackbox from a process with administrator rights.
func hand(port int, token, path string, value any) error {
	content, err := json.Marshal(value)
	if err != nil {
		return err
	}
	request, err := http.NewRequest("POST", "http://127.0.0.1:"+strconv.Itoa(port)+"/cli/"+path, strings.NewReader(string(content)))
	if err != nil {
		return err
	}
	request.Header.Set(deepHeader, token)
	response, err := (&http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil}}).Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New(response.Status)
	}
	return nil
}
