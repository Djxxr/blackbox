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

// Deep scan robi osobny proces z prawami administratora. Zna tylko port i jednorazowy token,
// a wynik oddaje tą samą lokalną drogą, więc nie zapisuje żadnego pliku jako administrator.

const (
	deepLimit  = 3 * time.Minute
	maxReport  = 4 << 20
	deepHeader = "X-Blackbox-Token"
)

// job to praca osobnego procesu z prawami administratora. Token jest ważny tylko dla tej jednej pracy.
type job struct {
	mutex   sync.Mutex
	token   string
	running bool
	failure string
	pulse   time.Time // ostatni znak życia
	percent int
	name    string
}

// begin rozpoczyna pracę albo zwraca pusty token, gdy poprzednia jeszcze trwa.
func (j *job) begin(name string) string {
	j.mutex.Lock()
	defer j.mutex.Unlock()
	if j.running {
		return ""
	}
	j.token, j.running, j.failure, j.pulse, j.percent, j.name = rand.Text(), true, "", time.Now(), -1, name
	return j.token
}

// end kończy pracę o podanym tokenie. Spóźniona wiadomość o wcześniejszej nic już nie zmieni.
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
		http.Error(w, "Najpierw włącz choć jedno źródło.", http.StatusBadRequest)
		return
	}
	s.scanAsAdmin(sources)
	reply(w, true, nil)
}

// readAllDisks czyta same dyski, za jedną zgodą i bez zaglądania do Settings.
func (s *Server) readAllDisks(w http.ResponseWriter, _ *http.Request) {
	s.scanAsAdmin([]string{string(deep.Smart)})
	reply(w, true, nil)
}

func (s *Server) scanAsAdmin(sources []string) {
	if token := s.scan.begin("deep"); token != "" {
		go func() {
			if s.elevate(&s.scan, token, "deep", strconv.Itoa(s.Port), token, strings.Join(sources, ",")) {
				time.Sleep(deepLimit)
				s.scan.end(token, "Odczyt trwał za długo i został przerwany.")
			}
		}()
	}
}

func (s *Server) receiveDeep(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get(deepHeader)
	if !s.scan.touch(token) {
		http.Error(w, "brak dostępu", http.StatusForbidden)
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
	s.scan.end(token, failure) // dopiero teraz, żeby okno zobaczyło koniec razem z wynikiem
	reply(w, true, err)
}

// SendDeep działa po drugiej stronie, w procesie z prawami administratora: czyta i oddaje wynik.
func SendDeep(port int, token string, names []string) error {
	var sources []deep.Source
	for _, name := range names {
		sources = append(sources, deep.Source(name))
	}
	return hand(port, token, "deep", deep.Collect(sources))
}

// hand oddaje coś działającemu Blackboxowi z procesu z prawami administratora.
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
