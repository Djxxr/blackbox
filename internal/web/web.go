// Package web serves the program's window and the data for it. It listens only on this computer,
// and lets in only a window opened by Blackbox itself.
package web

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"blackbox/internal/apps"
	"blackbox/internal/boost"
	"blackbox/internal/box"
	"blackbox/internal/cooling"
	"blackbox/internal/diagnose"
	"blackbox/internal/disks"
	"blackbox/internal/eventlog"
	"blackbox/internal/fresh"
	"blackbox/internal/helper"
	"blackbox/internal/meter"
	"blackbox/internal/optimize"
	"blackbox/internal/settings"
	"blackbox/internal/stress"
	"blackbox/internal/tune"
)

//go:embed ui
var content embed.FS

const (
	usualAddress = "127.0.0.1:47610"
	cookie       = "blackbox"
	secretHeader = "X-Blackbox"
	ticketLife   = time.Minute
	maxBuckets   = 2000
	maxReplay    = 600
	maxRequest   = 4096
	policy       = "default-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

// Desk is the program's actions that the window may order.
type Desk struct {
	Version         string
	Directory       string // where the recordings are, to show in the window
	Settings        *settings.Store
	Autostart       func() bool
	SetAutostart    func(bool) error
	Elevate         func(arguments ...string) error
	OpenPath        func(path string) error
	StartupSettings func() error
	OpenDriverSite  func() error
	ElevateAndWait  func(arguments ...string) error // comes back when the work is done, for installing
	OpenWeb         func(address string) error      // a page in the ordinary browser
	OpenApps        func() error
	StartInstalled  func() error // starts the installed program in the background, which will replace this one
	Sensors         *helper.Manager
	Tuning          *tune.Manager
	Boost           *boost.Boost
	Stress          *stress.Manager
	Cooling         *cooling.Manager
	OpenScreen      func(address string) error // a system settings screen from the list in tune.SystemScreens
	Stop            func()
}

type Server struct {
	Secret string // only this user knows it, from a file in their folder
	Port   int

	box       *box.Box
	desk      Desk
	session   string
	listener  net.Listener
	mutex     sync.Mutex
	tickets   map[string]time.Time
	scan      job
	care      job // tasks from Maintenance
	watch     *meter.Watch
	storage   optimize.Storage
	finder    optimize.Finder
	speed     disks.Speed
	queue     apps.Queue
	updates   updates
	play      job // a one-time FPS measurement
	playStop  atomic.Bool
	hunt      job // recording a freeze
	back      job // going back to the previous driver
	backIssue diagnose.Issue
	phones    phones
	huntStop  chan struct{}
	huntMutex sync.Mutex
	batch     job // programs installed by the administrator process
	fresh     *fresh.Runner
	packing   packing

	logMutex  sync.Mutex // only one question reads the system log at a time
	logGroups []eventlog.Group
	logCut    bool
	logDays   int
	logRead   time.Time
}

func Listen(box *box.Box, desk Desk) (*Server, error) {
	// A fixed port lets the window remember its settings, but when it is taken any other will do.
	left := takeOver(desk.Directory)
	address := usualAddress
	if left.Port > 0 { // the open window of the previous version knows only this one
		address = net.JoinHostPort("127.0.0.1", strconv.Itoa(left.Port))
	}
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		listener, err = net.Listen("tcp4", "127.0.0.1:0")
	}
	if err != nil {
		return nil, err
	}
	server := &Server{
		Secret: rand.Text(), Port: listener.Addr().(*net.TCPAddr).Port,
		box: box, desk: desk, session: rand.Text(), listener: listener, tickets: map[string]time.Time{},
		watch: meter.NewWatch(),
	}
	if left.Pass != "" {
		server.tickets[left.Pass] = time.Now()
	}
	server.prepareApps()
	server.storage.Directory = desk.Directory
	return server, nil
}

// read reads a short answer from the window. The length is limited, because the window never sends anything large.
func read(w http.ResponseWriter, r *http.Request, value any) bool {
	return readUpTo(w, r, maxRequest, value)
}

func readUpTo(w http.ResponseWriter, r *http.Request, most int64, value any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, most)).Decode(value); err != nil {
		http.Error(w, "unintelligible request", http.StatusBadRequest)
		return false
	}
	return true
}

// Serve works until the program closes.
func (s *Server) Serve() error {
	server := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	return server.Serve(s.listener)
}

func (s *Server) handler() http.Handler {
	ui, _ := fs.Sub(content, "ui")
	files := http.FileServerFS(ui)

	inside := http.NewServeMux()
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET /api/now":                s.now,
		"GET /api/issues":             s.issues,
		"GET /api/report":             s.report,
		"GET /api/tape":               s.tape,
		"GET /api/moment":             s.moment,
		"GET /api/replay":             s.replay,
		"GET /api/changes":            s.changes,
		"GET /api/state":              s.state,
		"GET /api/load":               s.load,
		"GET /api/sensors":            s.sensors,
		"GET /api/parts":              s.parts,
		"GET /api/slowdown":           s.slowdown,
		"GET /api/slowtimes":          s.slowTimes,
		"GET /api/log":                s.eventLog,
		"GET /api/driver":             s.driver,
		"POST /api/driver":            s.changeDriver,
		"GET /api/settings":           s.readSettings,
		"POST /api/settings":          s.changeSettings,
		"POST /api/autostart":         s.autostart,
		"POST /api/erase":             s.erase,
		"POST /api/open":              s.open,
		"GET /api/deep":               s.deep,
		"POST /api/deep":              s.startDeep,
		"GET /api/check":              s.check,
		"GET /api/tune":               s.tuning,
		"POST /api/tune":              s.changeTuning,
		"POST /api/tune/undo":         s.undoTuning,
		"GET /api/effect":             s.effect,
		"GET /api/programs":           s.programs,
		"POST /api/programs":          s.changeProgram,
		"GET /api/boost":              s.boost,
		"POST /api/boost":             s.changeBoost,
		"GET /api/maintenance":        s.maintenance,
		"POST /api/maintenance":       s.startMaintenance,
		"POST /api/screen":            s.screen,
		"GET /api/network":            s.network,
		"GET /api/connections":        s.connections,
		"GET /api/stability":          s.stability,
		"POST /api/stability":         s.startStability,
		"POST /api/stability/stop":    s.stopStability,
		"POST /api/stability/screen":  s.stabilityScreen,
		"GET /api/apps":               s.apps,
		"GET /api/apps/queue":         s.appQueue,
		"POST /api/apps/search":       s.searchApps,
		"POST /api/apps/do":           s.changeApps,
		"POST /api/apps/stop":         s.stopApps,
		"POST /api/apps/clean":        s.cleanApps,
		"GET /api/cooling":            s.cooling,
		"GET /api/cooling/trail":      s.coolingTrail,
		"GET /api/cooling/neighbours": s.coolingNeighbours,
		"POST /api/cooling/service":   s.coolingService,
		"POST /api/cooling/config":    s.coolingConfig,
		"POST /api/cooling/act":       s.coolingAct,
		"POST /api/cooling/preview":   s.coolingPreview,
		"GET /api/fresh":              s.readFresh,
		"POST /api/fresh/save":        s.saveFresh,
		"POST /api/fresh/load":        s.loadFresh,
		"POST /api/fresh/upload":      s.uploadFresh,
		"POST /api/fresh/pick":        s.pickFresh,
		"POST /api/fresh/start":       s.startFresh,
		"POST /api/fresh/stop":        s.stopFresh,
		"GET /api/startup":            s.startup,
		"POST /api/startup":           s.switchStartup,
		"POST /api/startup/settings":  s.startupSettings,
		"GET /api/storage":            s.readStorage,
		"POST /api/storage":           s.scanStorage,
		"POST /api/storage/remove":    s.removeStorage,
		"POST /api/storage/free":      s.freeStorage,
		"GET /api/games":              s.games,
		"POST /api/games/forget":      s.forgetGame,
		"POST /api/games/fans":        s.gameFans,
		"POST /api/games/measure":     s.measureGames,
		"POST /api/games/allow":       s.allowGames,
		"GET /language.json":          dictionary,
		"GET /{$}":                    page(ui),
		"GET /api/setup":              s.setup,
		"POST /api/setup":             s.changeSetup,
		"GET /api/freeze":             s.freeze,
		"POST /api/freeze":            s.startFreeze,
		"POST /api/freeze/watch":      s.watchFreezes,
		"GET /api/rollback":           s.rollback,
		"GET /api/phone":              s.phone,
		"POST /api/phone":             s.readPhone,
		"POST /api/rollback":          s.startRollback,
		"GET /api/twins":              s.twins,
		"POST /api/twins":             s.findTwins,
		"POST /api/twins/remove":      s.removeTwins,
		"GET /api/disks":              s.disks,
		"POST /api/disks/refresh":     s.refreshDisks,
		"POST /api/disks/all":         s.readAllDisks,
		"POST /api/disks/speed":       s.speedTest,
		"GET /api/cleanup":            s.cleanups,
		"POST /api/cleanup":           s.clean,
	} {
		inside.HandleFunc(pattern, handler)
	}
	inside.Handle("GET /", files)

	outside := http.NewServeMux()
	outside.HandleFunc("GET /enter", s.enter)
	outside.HandleFunc("POST /cli/ticket", s.withSecret(func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]string{"ticket": s.Ticket()}, nil)
	}))
	outside.HandleFunc("POST /cli/stop", s.withSecret(func(w http.ResponseWriter, _ *http.Request) {
		reply(w, true, nil)
		go s.desk.Stop()
	}))
	outside.HandleFunc("POST /cli/deep", s.receiveDeep)
	outside.HandleFunc("POST /cli/apps", s.receiveApp)
	outside.HandleFunc("POST /cli/trace", s.receiveTrace)
	outside.HandleFunc("POST /cli/games", s.receiveGame)
	outside.HandleFunc("POST /cli/driver", s.receiveRollback)
	outside.HandleFunc("POST /cli/games/pulse", s.receiveGamePulse)
	outside.HandleFunc("POST /cli/trace/pulse", s.receiveTracePulse)
	outside.HandleFunc("POST /cli/pulse", s.receivePulse)
	outside.HandleFunc("POST /cli/maintenance", s.receiveMaintenance)
	outside.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		entry, err := r.Cookie(cookie)
		if err != nil || !same(entry.Value, s.session) {
			http.Error(w, "Open the window from the Blackbox icon.", http.StatusForbidden)
			return
		}
		inside.ServeHTTP(w, r)
	})

	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(s.Port))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A foreign page could pretend to be this address with its own domain name.
		if r.Host != address {
			http.Error(w, "invalid address", http.StatusMisdirectedRequest)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+address {
			http.Error(w, "foreign site", http.StatusForbidden)
			return
		}
		header := w.Header()
		header.Set("Content-Security-Policy", policy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Cache-Control", "no-store")
		outside.ServeHTTP(w, r)
	})
}

// Ticket is a one-time pass. The window's address is visible on the list of processes, so it can't contain a permanent password.
func (s *Server) Ticket() string {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	for old, issued := range s.tickets {
		if time.Since(issued) > ticketLife {
			delete(s.tickets, old)
		}
	}
	ticket := rand.Text()
	s.tickets[ticket] = time.Now()
	return ticket
}

// Place adds to the entry address the view that should open.
func Place(address, place string) string {
	if place == "" {
		return address
	}
	return address + "&place=" + url.QueryEscape(place)
}

func (s *Server) enter(w http.ResponseWriter, r *http.Request) {
	ticket := r.URL.Query().Get("ticket")
	s.mutex.Lock()
	issued, known := s.tickets[ticket]
	delete(s.tickets, ticket)
	s.mutex.Unlock()
	if !known || time.Since(issued) > ticketLife {
		http.Error(w, "This link no longer works. Open the window from the Blackbox icon.", http.StatusForbidden)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: s.session, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/"+anchor(r.URL.Query().Get("place")), http.StatusSeeOther)
}

var viewName = regexp.MustCompile(`^[a-z]+(/[a-z]+)?$`)

// anchor lets through only the name of a view, so that the entry address can't lead anywhere else.
func anchor(place string) string {
	if !viewName.MatchString(place) {
		return ""
	}
	return "#" + place
}

func (s *Server) withSecret(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !same(r.Header.Get(secretHeader), s.Secret) {
			http.Error(w, "no access", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func span(w http.ResponseWriter, r *http.Request) (from, to int64, ok bool) {
	from, errFrom := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
	to, errTo := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
	if errFrom != nil || errTo != nil || from < 0 || to < from {
		http.Error(w, "invalid range", http.StatusBadRequest)
		return 0, 0, false
	}
	return from, to, true
}

func reply(w http.ResponseWriter, value any, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(value)
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
