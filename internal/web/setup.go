package web

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"blackbox/internal/box"
	"blackbox/internal/language"
	"blackbox/internal/setup"
	"blackbox/internal/update"
)

const (
	updateEvery = 24 * time.Hour
	lookAgain   = 10 * time.Minute
	handover    = "handover.json"
)

type updates struct {
	mutex   sync.Mutex
	at      time.Time
	release update.Release
	signed  []byte
	step    string
	stage   string
	percent int
	failure string
	later   time.Time
	told    string
}

func (s *Server) setup(w http.ResponseWriter, _ *http.Request) {
	s.updates.mutex.Lock()
	defer s.updates.mutex.Unlock()
	fresh := ""
	if update.Newer(s.updates.release.Version, s.desk.Version) && s.updates.release.Version != "" {
		fresh = s.updates.release.Version
	}
	notes := s.updates.release.News[language.Code()]
	if len(notes) == 0 {
		notes = s.updates.release.News["en"]
	}
	reply(w, map[string]any{"setup": setup.Now(), "version": s.desk.Version, "available": update.Available(), "fresh": fresh, "notes": append([]string{}, notes...),
		"skipped": fresh != "" && fresh == s.desk.Settings.Get().Skipped, "later": time.Since(s.updates.later) < updateEvery, "code": update.Code(s.updates.release) != "",
		"at": s.updates.at, "stage": s.updates.stage, "step": s.updates.step, "percent": s.updates.percent, "failure": s.updates.failure}, nil)
}

func (s *Server) work(step string, do func() error) bool {
	s.updates.mutex.Lock()
	defer s.updates.mutex.Unlock()
	if s.updates.step != "" {
		return false
	}
	s.updates.step, s.updates.stage, s.updates.failure, s.updates.percent = step, "", "", -1
	go func() {
		err := do()
		s.updates.mutex.Lock()
		defer s.updates.mutex.Unlock()
		if s.updates.step = ""; err != nil {
			s.updates.failure = err.Error()
		}
	}()
	return true
}

func (s *Server) changeSetup(w http.ResponseWriter, r *http.Request) {
	var action string
	if !read(w, r, &action) {
		return
	}
	started, pass := false, rand.Text()
	switch action {
	case "install":
		started = s.work("Installing", func() error {
			s.stage("install", "Installing. The system will ask for approval.")
			if err := s.desk.ElevateAndWait(setup.CommandInstall); err != nil {
				return err
			}
			return s.handOver(pass)
		})
	case "check":
		started = s.work("Checking", s.checkUpdate)
	case "update":
		started = s.work("Downloading", func() error { return s.applyUpdate(pass) })
	case "look":
		s.look()
		reply(w, true, nil)
		return
	case "later":
		s.updates.mutex.Lock()
		s.updates.later = time.Now()
		s.updates.mutex.Unlock()
		reply(w, true, nil)
		return
	case "code":
		s.updates.mutex.Lock()
		address := update.Code(s.updates.release)
		s.updates.mutex.Unlock()
		if address == "" {
			http.Error(w, "unknown action", http.StatusBadRequest)
			return
		}
		reply(w, true, s.desk.OpenWeb(address))
		return
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}
	if !started {
		http.Error(w, "The previous action is still running.", http.StatusConflict)
		return
	}
	reply(w, pass, nil)
}

func (s *Server) look() {
	s.updates.mutex.Lock()
	due := s.updates.step == "" && time.Since(s.updates.at) > lookAgain
	s.updates.mutex.Unlock()
	if !due || !s.desk.Settings.Get().Updates || !update.Available() || setup.Now().Managed {
		return
	}
	if err := s.checkUpdate(); err != nil {
		log.Print("Updates: ", err)
	}
}

func (s *Server) stage(stage, step string) {
	s.updates.mutex.Lock()
	defer s.updates.mutex.Unlock()
	s.updates.stage, s.updates.step, s.updates.percent = stage, step, -1
}

func (s *Server) handOver(pass string) error {
	content, err := json.Marshal(handing{pass, s.Port})
	if err == nil {
		err = os.WriteFile(filepath.Join(s.desk.Directory, handover), content, 0o600)
	}
	if err != nil {
		return err
	}
	s.stage("start", "Starting the new version")
	return s.desk.StartInstalled()
}

type handing struct {
	Pass string `json:"pass"`
	Port int    `json:"port"`
}

func takeOver(directory string) (left handing) {
	path := filepath.Join(directory, handover)
	info, err := os.Stat(path)
	if err != nil {
		return left
	}
	content, err := os.ReadFile(path)
	os.Remove(path)
	if err != nil || time.Since(info.ModTime()) > ticketLife || json.Unmarshal(content, &left) != nil || len(left.Pass) < 26 {
		return handing{}
	}
	return left
}

func (s *Server) checkUpdate() error {
	release, signed, err := update.Check(context.Background())
	if err != nil {
		return err
	}
	s.updates.mutex.Lock()
	defer s.updates.mutex.Unlock()
	s.updates.release, s.updates.signed, s.updates.at = release, signed, time.Now()
	return nil
}

func (s *Server) applyUpdate(pass string) error {
	s.updates.mutex.Lock()
	s.updates.stage = "download"
	release, signed := s.updates.release, s.updates.signed
	s.updates.mutex.Unlock()
	path, err := update.Download(context.Background(), release, s.desk.Directory, func(percent int) {
		s.updates.mutex.Lock()
		s.updates.percent = percent
		s.updates.mutex.Unlock()
	})
	if err != nil {
		return err
	}
	defer os.Remove(path)
	description := filepath.Join(s.desk.Directory, "update.json")
	if err := os.WriteFile(description, signed, 0o600); err != nil {
		return err
	}
	defer os.Remove(description)
	s.stage("install", "Installing. The system will ask for approval.")
	if err := s.desk.ElevateAndWait(setup.CommandUpdate, path, description); err != nil {
		return err
	}
	return s.handOver(pass)
}

func (s *Server) tellFresh() {
	s.updates.mutex.Lock()
	fresh := s.updates.release.Version
	quiet := fresh == "" || fresh == s.desk.Settings.Get().Skipped || fresh == s.updates.told || !update.Newer(fresh, s.desk.Version)
	if !quiet {
		s.updates.told = fresh
	}
	s.updates.mutex.Unlock()
	if !quiet {
		s.box.Tell(box.Alert{Title: "A new version of Blackbox is available", Text: "Click to see what changed and install it.", Place: "settings/about"})
	}
}

func (s *Server) FollowUpdates(stop <-chan struct{}) {
	if !update.Available() {
		return
	}
	for wait := 5 * time.Minute; ; wait = time.Hour {
		select {
		case <-stop:
			return
		case <-time.After(wait):
		}
		s.updates.mutex.Lock()
		due := time.Since(s.updates.at) > updateEvery
		s.updates.mutex.Unlock()
		if s.desk.Settings.Get().Updates && due {
			if err := s.checkUpdate(); err != nil {
				log.Print("Updates: ", err)
			}
			s.tellFresh()
		}
	}
}
