package web

import (
	"net/http"
	"slices"
	"strings"

	"blackbox/internal/deep"
	"blackbox/internal/optimize"
	"blackbox/internal/trash"
)

// Disks: state, speed, a map of space and duplicates. Deleting always goes through the bin.

func (s *Server) storageState(w http.ResponseWriter, err error) {
	state := s.storage.State()
	busy := []string{}
	if len(state.Spares) > 0 {
		names := s.running()
		for _, one := range state.Spares {
			if one.Busy(names) {
				busy = append(busy, one.ID)
			}
		}
	}
	reply(w, map[string]any{"scan": state, "volumes": optimize.Volumes(), "busy": busy}, err)
}

func (s *Server) readStorage(w http.ResponseWriter, _ *http.Request) { s.storageState(w, nil) }

func (s *Server) scanStorage(w http.ResponseWriter, r *http.Request) {
	var ask struct {
		Start  bool   `json:"start"`
		Volume string `json:"volume"`
	}
	if !read(w, r, &ask) {
		return
	}
	if ask.Start {
		s.storageState(w, s.storage.Start(ask.Volume))
		return
	}
	s.storage.Stop()
	s.storageState(w, nil)
}

func (s *Server) removeStorage(w http.ResponseWriter, r *http.Request) {
	var path string
	if read(w, r, &path) {
		s.storageState(w, s.storage.Remove(path, trash.Put))
	}
}

// running gives the names of running programs, in lower case and without .exe.
func (s *Server) running() map[string]bool {
	names := map[string]bool{}
	list, _ := s.watch.Names()
	for _, name := range list {
		names[strings.TrimSuffix(strings.ToLower(name), ".exe")] = true
	}
	return names
}

func (s *Server) freeStorage(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if !readUpTo(w, r, maxApps, &ids) {
		return
	}
	freed, err := s.storage.Free(ids, s.running, trash.Put)
	reply(w, freed, err)
}

func (s *Server) twins(w http.ResponseWriter, _ *http.Request) { reply(w, s.finder.State(), nil) }

func (s *Server) findTwins(w http.ResponseWriter, r *http.Request) {
	var ask struct {
		Start  bool   `json:"start"`
		Folder string `json:"folder"`
	}
	if !read(w, r, &ask) {
		return
	}
	var err error
	if ask.Start {
		err = s.finder.Start(ask.Folder)
	} else {
		s.finder.Stop()
	}
	reply(w, s.finder.State(), err)
}

func (s *Server) removeTwins(w http.ResponseWriter, r *http.Request) {
	var paths []string
	if readUpTo(w, r, maxApps, &paths) {
		freed, err := s.finder.Remove(paths, trash.Put)
		failure := ""
		if err != nil {
			failure = err.Error()
		}
		reply(w, map[string]any{"freed": freed, "failure": failure}, nil)
	}
}

func (s *Server) disks(w http.ResponseWriter, _ *http.Request) {
	views, at, failure := s.box.Disks.Views()
	s.scan.mutex.Lock()
	reading, refused := s.scan.running, s.scan.failure
	s.scan.mutex.Unlock()
	if report := s.box.Deep(); refused == "" && report != nil {
		refused = report.Problems[deep.Smart]
	}
	reply(w, map[string]any{"reading": reading, "refused": refused, "disks": views, "at": at, "failure": failure, "speed": s.speed.State(), "volumes": optimize.Volumes(), "driver": s.desk.Sensors.State()}, nil)
}

func (s *Server) refreshDisks(w http.ResponseWriter, r *http.Request) {
	s.box.RefreshDisks()
	s.disks(w, r)
}

func (s *Server) speedTest(w http.ResponseWriter, r *http.Request) {
	var volume string
	if !read(w, r, &volume) {
		return
	}
	volumes := optimize.Volumes()
	switch at := slices.Index(volumes, volume); {
	case volume == "":
		s.speed.Stop()
		reply(w, s.speed.State(), nil)
	case at < 0:
		http.Error(w, "This disk is no longer here.", http.StatusBadRequest)
	default:
		directory := volume
		if at == 0 { // on the system disk a standard account writes only in its own folder
			directory = s.desk.Directory
		}
		err := s.speed.Start(volume, directory)
		reply(w, s.speed.State(), err)
	}
}
