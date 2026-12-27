package web

import (
	"net/http"
	"path/filepath"
	"time"

	"blackbox/internal/box"
	"blackbox/internal/graphics"
	"blackbox/internal/optimize"
	"blackbox/internal/settings"
)

// Czynności, które coś zmieniają. Każda odpowiada jednemu kliknięciu w oknie.

const usageBack = 7 * 24 * time.Hour

func (s *Server) readSettings(w http.ResponseWriter, _ *http.Request) {
	reply(w, map[string]any{
		"settings": s.desk.Settings.Get(), "intervals": settings.Intervals, "keeps": settings.Keeps,
		"cards": graphics.Names(), "autostart": s.desk.Autostart(), "directory": s.desk.Directory, "size": s.box.Size(),
	}, nil)
}

func (s *Server) changeSettings(w http.ResponseWriter, r *http.Request) {
	before := s.desk.Settings.Get()
	after := before // pola, których okno nie przysłało, zostają bez zmian
	if !read(w, r, &after) {
		return
	}
	err := s.desk.Settings.Set(after)
	if err == nil {
		s.box.Apply(before, after)
	}
	reply(w, s.desk.Settings.Get(), err)
}

func (s *Server) autostart(w http.ResponseWriter, r *http.Request) {
	var on bool
	if read(w, r, &on) {
		err := s.desk.SetAutostart(on)
		reply(w, s.desk.Autostart(), err)
	}
}

func (s *Server) erase(w http.ResponseWriter, r *http.Request) {
	var sure bool
	if !read(w, r, &sure) {
		return
	}
	if !sure {
		http.Error(w, "brak potwierdzenia", http.StatusBadRequest)
		return
	}
	reply(w, true, s.box.Erase())
}

// open otwiera katalog w systemowym menedżerze plików, ale tylko własny albo taki, który był w skanie dysku.
func (s *Server) open(w http.ResponseWriter, r *http.Request) {
	var path string
	if !read(w, r, &path) {
		return
	}
	path = filepath.Clean(path)
	if path != filepath.Clean(s.desk.Directory) && !s.storage.Has(path) {
		http.Error(w, "nieznany katalog", http.StatusForbidden)
		return
	}
	reply(w, true, s.desk.OpenPath(path))
}

func (s *Server) startup(w http.ResponseWriter, _ *http.Request) {
	now := time.Now()
	usage, err := s.box.Load(now.Add(-usageBack).UnixMilli(), now.UnixMilli())
	if usage == nil {
		usage = []box.Usage{}
	}
	reply(w, map[string]any{"items": append([]optimize.StartupItem{}, optimize.Startup()...), "usage": usage}, err)
}

func (s *Server) switchStartup(w http.ResponseWriter, r *http.Request) {
	var change struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	}
	if read(w, r, &change) {
		reply(w, change.On, optimize.SetStartup(change.ID, change.On))
	}
}

func (s *Server) startupSettings(w http.ResponseWriter, _ *http.Request) {
	reply(w, true, s.desk.StartupSettings())
}

func (s *Server) cleanups(w http.ResponseWriter, _ *http.Request) { reply(w, optimize.Cleanups(), nil) }

func (s *Server) clean(w http.ResponseWriter, r *http.Request) {
	var id string
	if read(w, r, &id) {
		cleaned, err := optimize.Clean(id)
		reply(w, cleaned, err)
	}
}

func (s *Server) driver(w http.ResponseWriter, _ *http.Request) {
	reply(w, s.desk.Sensors.State(), nil)
}

// changeDriver uruchamia jedną z czynności na sterowniku i usłudze czujników. Zgodę i tak daje człowiek w oknie systemu.
func (s *Server) changeDriver(w http.ResponseWriter, r *http.Request) {
	var action string
	if !read(w, r, &action) {
		return
	}
	do, known := map[string]func() error{
		"install": s.desk.Sensors.Install, "remove": s.desk.Sensors.Remove, "retry": s.desk.Sensors.Retry,
		"site": s.desk.OpenDriverSite, "apps": s.desk.OpenApps,
	}[action]
	if !known {
		http.Error(w, "nieznana czynność", http.StatusBadRequest)
		return
	}
	err := do()
	s.box.Wake()
	reply(w, s.desk.Sensors.State(), err)
}
