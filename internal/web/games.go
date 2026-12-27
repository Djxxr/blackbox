package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"blackbox/internal/cooling"
	"blackbox/internal/frames"
)

// Games: FPS without touching the game, and a profile for each game.

const (
	logsBack    = 60 * 24 * time.Hour
	longestPlay = 6 * time.Hour
	maxFrames   = 2 << 20
	framesAllow = "allow"
	framesDeny  = "deny"
)

func (s *Server) games(w http.ResponseWriter, _ *http.Request) {
	if !frames.Supported {
		for _, session := range mangoLogs() {
			s.box.KeepGame(session)
		}
	}
	running, denied := s.box.Measuring()
	s.play.mutex.Lock()
	once, failure := s.play.running, s.play.failure
	if once && time.Since(s.play.pulse) > silence {
		once = false
	}
	s.play.mutex.Unlock()
	var fans map[string]cooling.Profile
	if state, err := cooling.Ask(); err == nil {
		fans = state.Config.Games
		if fans == nil {
			fans = map[string]cooling.Profile{}
		}
	}
	sessions := s.box.GamesPlayed()
	if sessions == nil {
		sessions = []*frames.Session{}
	}
	reply(w, map[string]any{"sessions": sessions, "supported": frames.Supported, "on": s.desk.Settings.Get().Frames, "running": running, "denied": denied, "once": once, "failure": failure, "fans": fans}, nil)
}

func (s *Server) forgetGame(w http.ResponseWriter, r *http.Request) {
	var one struct {
		Game string `json:"game"`
		From int64  `json:"from"`
	}
	if read(w, r, &one) {
		reply(w, true, s.box.ForgetGame(one.Game, one.From))
	}
}

// gameFans chooses the fan profile for the time of a game. Empty text means no change.
func (s *Server) gameFans(w http.ResponseWriter, r *http.Request) {
	var change struct {
		Game    string          `json:"game"`
		Profile cooling.Profile `json:"profile"`
	}
	if !read(w, r, &change) {
		return
	}
	state, err := cooling.Ask()
	if err != nil {
		reply(w, nil, err)
		return
	}
	if state.Config.Games == nil {
		state.Config.Games = map[string]cooling.Profile{}
	}
	if change.Profile == "" {
		delete(state.Config.Games, change.Game)
	} else {
		state.Config.Games[change.Game] = change.Profile
	}
	_, err = cooling.Send(state.Config)
	reply(w, true, err)
}

// measureGames measures once, in the administrator process, until stopped. It leaves nothing behind.
func (s *Server) measureGames(w http.ResponseWriter, r *http.Request) {
	var on bool
	if !read(w, r, &on) {
		return
	}
	if !on {
		s.playStop.Store(true)
		reply(w, true, nil)
		return
	}
	token := s.play.begin("frames")
	if token == "" {
		http.Error(w, "A measurement is already running.", http.StatusConflict)
		return
	}
	s.playStop.Store(false)
	go s.elevate(&s.play, token, frames.Command, strconv.Itoa(s.Port), token)
	reply(w, true, nil)
}

// allowGames asks for a lasting approval: Windows adds the account to the group that may listen to such events.
func (s *Server) allowGames(w http.ResponseWriter, r *http.Request) {
	var on bool
	if !read(w, r, &on) {
		return
	}
	user, err := cooling.User()
	if err == nil {
		action := framesDeny
		if on {
			action = framesAllow
		}
		err = s.desk.Elevate(frames.Command, action, user)
	}
	reply(w, true, err)
}

func (s *Server) receiveGamePulse(w http.ResponseWriter, r *http.Request) {
	if !s.play.touch(r.Header.Get(deepHeader)) {
		http.Error(w, "no access", http.StatusForbidden)
		return
	}
	if s.playStop.Load() {
		http.Error(w, "stopped", http.StatusGone)
		return
	}
	reply(w, true, nil)
}

func (s *Server) receiveGame(w http.ResponseWriter, r *http.Request) {
	var result struct {
		Session *frames.Session `json:"session"`
		End     bool            `json:"end"`
		Failure string          `json:"failure"`
	}
	token := r.Header.Get(deepHeader)
	if !s.play.touch(token) || json.NewDecoder(http.MaxBytesReader(w, r.Body, maxFrames)).Decode(&result) != nil {
		http.Error(w, "no access", http.StatusForbidden)
		return
	}
	if result.End {
		s.play.end(token, result.Failure)
		reply(w, true, nil)
		return
	}
	reply(w, true, s.box.KeepGame(result.Session))
}

// RunFrames runs in the administrator process: it measures or changes the lasting approval.
func RunFrames(arguments []string) error {
	if len(arguments) != 2 {
		return http.ErrNotSupported
	}
	if arguments[0] == framesAllow || arguments[0] == framesDeny {
		return frames.Allow(arguments[1], arguments[0] == framesAllow)
	}
	port, err := strconv.Atoi(arguments[0])
	if err != nil {
		return err
	}
	token := arguments[1]
	if err := hand(port, token, "games/pulse", 0); err != nil {
		return err
	}
	began := time.Now()
	err = frames.Run(nil, func(session *frames.Session) {
		hand(port, token, "games", map[string]any{"session": session})
	}, func() bool { return time.Since(began) < longestPlay && hand(port, token, "games/pulse", 0) == nil })
	failure := ""
	if err != nil {
		failure = err.Error()
	}
	return hand(port, token, "games", map[string]any{"end": true, "failure": failure})
}
