package web

import (
	"net/http"
	"slices"
	"sync"
	"time"

	"blackbox/internal/apps"
	"blackbox/internal/phone"
)

const (
	phoneIdle    = 2 * time.Minute
	phonesAnswer = 3 * time.Second
)

type phones struct {
	mutex   sync.Mutex
	reader  phone.Reader
	list    []phone.Phone
	listed  time.Time
	running string
	failure string
	report  *phone.Report
	asked   time.Time
	closing bool
}

var adbPackage = map[string]string{"winget": "Google.PlatformTools", "pacman": "android-tools", "apt": "adb", "dnf": "android-tools"}

func (s *Server) phone(w http.ResponseWriter, _ *http.Request) {
	ready := phone.Find() != ""
	answer := map[string]any{"adb": ready, "phones": []phone.Phone{}, "package": nil}
	if !ready {
		for _, manager := range apps.Managers() {
			if id := adbPackage[manager]; id != "" && answer["package"] == nil {
				answer["package"] = map[string]string{"id": id, "source": manager, "name": "Android platform tools"}
			}
		}
		reply(w, answer, nil)
		return
	}
	p := &s.phones
	p.mutex.Lock()
	defer p.mutex.Unlock()
	p.asked = time.Now()
	if !p.closing {
		p.closing = true
		go p.closeLater()
	}
	if p.running == "" && time.Since(p.listed) > phonesAnswer {
		list, err := p.reader.Phones()
		p.list, p.listed = list, time.Now()
		if err != nil {
			answer["failure"] = err.Error()
		}
	}
	if p.list != nil {
		answer["phones"] = p.list
	}
	if p.failure != "" {
		answer["failure"] = p.failure
	}
	answer["running"], answer["report"] = p.running, p.report
	reply(w, answer, nil)
}

func (s *Server) readPhone(w http.ResponseWriter, r *http.Request) {
	var serial string
	if !read(w, r, &serial) {
		return
	}
	p := &s.phones
	p.mutex.Lock()
	defer p.mutex.Unlock()
	if serial == "" {
		p.report, p.failure = nil, ""
		reply(w, true, nil)
		return
	}
	if p.running != "" || !slices.ContainsFunc(p.list, func(one phone.Phone) bool { return one.Serial == serial && one.State == "ready" }) {
		http.Error(w, "This phone isn't ready.", http.StatusConflict)
		return
	}
	p.running, p.failure = serial, ""
	go func() {
		report, err := p.reader.Read(serial)
		p.mutex.Lock()
		defer p.mutex.Unlock()
		p.running, p.asked = "", time.Now()
		if err != nil {
			p.failure = err.Error()
			return
		}
		p.report = &report
	}()
	reply(w, true, nil)
}

func (p *phones) closeLater() {
	for {
		time.Sleep(phoneIdle / 4)
		p.mutex.Lock()
		if p.running == "" && time.Since(p.asked) > phoneIdle {
			p.closing = false
			p.mutex.Unlock()
			p.reader.Close()
			return
		}
		p.mutex.Unlock()
	}
}

func (s *Server) Close() { s.phones.reader.Close() }
