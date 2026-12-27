package web

import (
	"context"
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

// Instalacja i aktualizacje. O nową wersję Blackbox pyta tylko po włączeniu albo po kliknięciu, a instaluje ją zawsze po zgodzie.

const updateEvery = 24 * time.Hour

type updates struct {
	mutex   sync.Mutex
	at      time.Time
	release update.Release
	signed  []byte
	step    string
	percent int
	failure string
	told    string // wersja, o której już było powiadomienie
}

func (s *Server) setup(w http.ResponseWriter, _ *http.Request) {
	s.updates.mutex.Lock()
	defer s.updates.mutex.Unlock()
	fresh := ""
	if update.Newer(s.updates.release.Version, s.desk.Version) && s.updates.release.Version != "" {
		fresh = s.updates.release.Version
	}
	notes := s.updates.release.Notes
	if language.English() && len(s.updates.release.English) > 0 {
		notes = s.updates.release.English
	}
	reply(w, map[string]any{"setup": setup.Now(), "version": s.desk.Version, "available": update.Available(), "fresh": fresh, "notes": append([]string{}, notes...),
		"at": s.updates.at, "step": s.updates.step, "percent": s.updates.percent, "failure": s.updates.failure}, nil)
}

func (s *Server) work(step string, do func() error) bool {
	s.updates.mutex.Lock()
	defer s.updates.mutex.Unlock()
	if s.updates.step != "" {
		return false
	}
	s.updates.step, s.updates.failure, s.updates.percent = step, "", -1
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
	started := false
	switch action {
	case "install":
		started = s.work("Instaluję. System zapyta o zgodę.", func() error {
			if err := s.desk.Elevate(setup.CommandInstall); err != nil {
				return err
			}
			return s.desk.StartInstalled()
		})
	case "check":
		started = s.work("Sprawdzam", s.checkUpdate)
	case "update":
		started = s.work("Pobieram", s.applyUpdate)
	default:
		http.Error(w, "nieznana czynność", http.StatusBadRequest)
		return
	}
	if !started {
		http.Error(w, "Poprzednia czynność jeszcze trwa.", http.StatusConflict)
		return
	}
	reply(w, true, nil)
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

func (s *Server) applyUpdate() error {
	s.updates.mutex.Lock()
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
	description := filepath.Join(s.desk.Directory, "aktualizacja.json")
	if err := os.WriteFile(description, signed, 0o600); err != nil {
		return err
	}
	defer os.Remove(description)
	if err := s.desk.Elevate(setup.CommandUpdate, path, description); err != nil {
		return err
	}
	return s.desk.StartInstalled()
}

// tellFresh mówi o nowej wersji raz, a nie co dobę.
func (s *Server) tellFresh() {
	s.updates.mutex.Lock()
	fresh := s.updates.release.Version
	quiet := fresh == "" || fresh == s.updates.told || !update.Newer(fresh, s.desk.Version)
	if !quiet {
		s.updates.told = fresh
	}
	s.updates.mutex.Unlock()
	if !quiet {
		s.box.Tell(box.Alert{Title: "Jest nowa wersja Blackboxa", Text: "Kliknij, żeby zobaczyć, co się zmieniło, i ją zainstalować.", Place: "settings/about"})
	}
}

// FollowUpdates raz na dobę pyta o nową wersję, jeśli ktoś to włączył. Mówi o niej w oknie, niczego nie pobiera.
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
				log.Print("Aktualizacje: ", err)
			}
			s.tellFresh()
		}
	}
}
