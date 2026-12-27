package web

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"blackbox/internal/cooling"
)

// Cooling: from the window to the service that controls fans. Decisions about safety are made in the service, not here.

const replayBack = 7 * 24 * time.Hour

// Programs that change the speed of fans too. Two at once would only disturb each other.
var rivals = map[string]string{
	"fancontrol.exe": "FanControl", "argusmonitor.exe": "Argus Monitor", "speedfan.exe": "SpeedFan", "siv.exe": "Gigabyte SIV", "gcc.exe": "Gigabyte Control Center",
	"icue.exe": "iCUE", "nzxt cam.exe": "NZXT CAM", "armourycrate.exe": "Armoury Crate", "msi center.exe": "MSI Center", "msiafterburner.exe": "MSI Afterburner",
	"coolercontrold": "CoolerControl", "fancontrol": "fancontrol from lm-sensors",
}

// Anti-cheats that may refuse to run a game when there is a driver with access to the hardware in the system.
var guards = map[string]string{
	"vgc.exe": "Vanguard", "vgtray.exe": "Vanguard", "faceitclient.exe": "FACEIT", "faceitservice.exe": "FACEIT", "sguard64.exe": "AntiCheatExpert", "sguardsvc64.exe": "AntiCheatExpert",
}

func (s *Server) cooling(w http.ResponseWriter, _ *http.Request) {
	reply(w, s.desk.Cooling.Overview(), nil)
}

// coolingNeighbours says what may clash with fan control on this computer.
func (s *Server) coolingNeighbours(w http.ResponseWriter, _ *http.Request) {
	found := map[string][]string{"rivals": {}, "guards": {}}
	groups, err := s.watch.Groups()
	for _, group := range groups {
		name := strings.ToLower(group.Name)
		for kind, list := range map[string]map[string]string{"rivals": rivals, "guards": guards} {
			if title := list[name]; title != "" && !slices.Contains(found[kind], title) {
				found[kind] = append(found[kind], title)
			}
		}
	}
	reply(w, found, err)
}

func (s *Server) coolingService(w http.ResponseWriter, r *http.Request) {
	var action string
	if !read(w, r, &action) {
		return
	}
	switch action {
	case "install":
		reply(w, true, s.desk.Cooling.Install())
	case "remove":
		reply(w, true, s.desk.Cooling.Remove())
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
	}
}

func (s *Server) coolingConfig(w http.ResponseWriter, r *http.Request) {
	var config cooling.Config
	if readUpTo(w, r, maxApps, &config) {
		state, err := cooling.Send(config)
		reply(w, state, err)
	}
}

func (s *Server) coolingAct(w http.ResponseWriter, r *http.Request) {
	var act struct {
		Do  string `json:"do"`
		Fan string `json:"fan"`
	}
	if !read(w, r, &act) {
		return
	}
	var state cooling.State
	var err error
	switch act.Do {
	case "find":
		state, err = cooling.FindFan(act.Fan)
	case "calibrate":
		state, err = cooling.CalibrateFan(act.Fan)
	case "cancel":
		state, err = cooling.CancelJob()
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}
	reply(w, state, err)
}

// coolingPreview works out what the given curves would do on the temperatures from the last week.
func (s *Server) coolingPreview(w http.ResponseWriter, r *http.Request) {
	var ask struct {
		Fan      cooling.Fan       `json:"fan"`
		Profiles []cooling.Profile `json:"profiles"`
	}
	if !readUpTo(w, r, maxApps, &ask) {
		return
	}
	if err := (cooling.Config{Profile: cooling.Normal, Fans: []cooling.Fan{ask.Fan}}).Check(); err != nil || len(ask.Profiles) > len(cooling.Profiles) {
		http.Error(w, "invalid curve", http.StatusBadRequest)
		return
	}
	now := time.Now()
	samples, err := s.box.Temperatures(now.Add(-replayBack).UnixMilli(), now.UnixMilli())
	previews := []cooling.Preview{}
	for _, profile := range ask.Profiles {
		previews = append(previews, cooling.Replay(ask.Fan, profile, samples))
	}
	reply(w, previews, err)
}

func (s *Server) coolingTrail(w http.ResponseWriter, _ *http.Request) {
	trail, err := cooling.AskTrail()
	reply(w, trail, err)
}
