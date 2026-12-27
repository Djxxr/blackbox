package web

import (
	"net/http"

	"blackbox/internal/stress"
)

// System, Network and Stability: where lags come from and whether the computer can take the load.

func (s *Server) network(w http.ResponseWriter, r *http.Request) {
	if from, to, ok := span(w, r); ok {
		result, err := s.box.Network(from, to)
		reply(w, result, err)
	}
}

func (s *Server) connections(w http.ResponseWriter, _ *http.Request) {
	result, err := s.box.Connections()
	reply(w, result, err)
}

// tested is the result of a test together with its explanation.
type tested struct {
	stress.Result
	Verdict stress.Verdict `json:"verdict"`
}

func (s *Server) stability(w http.ResponseWriter, _ *http.Request) {
	status := s.desk.Stress.Status()
	results := []tested{}
	for _, result := range status.Results {
		results = append(results, tested{result, result.Verdict()})
	}
	readings, _, _ := s.box.Sensors()
	reply(w, map[string]any{"current": status.Current, "core": status.Core, "results": results, "lengths": stress.Lengths, "readings": readings}, nil)
}

func (s *Server) startStability(w http.ResponseWriter, r *http.Request) {
	var plan struct {
		Parts   []stress.Part `json:"parts"`
		Minutes int           `json:"minutes"`
	}
	if read(w, r, &plan) {
		reply(w, true, s.desk.Stress.Start(plan.Parts, plan.Minutes))
	}
}

func (s *Server) stopStability(w http.ResponseWriter, _ *http.Request) {
	s.desk.Stress.Stop()
	reply(w, true, nil)
}

func (s *Server) stabilityScreen(w http.ResponseWriter, r *http.Request) {
	var screen stress.Screen
	if read(w, r, &screen) {
		s.desk.Stress.Report(screen)
		reply(w, true, nil)
	}
}
