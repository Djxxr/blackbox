// Package web podaje okno programu i dane dla niego. Słucha tylko na tym komputerze,
// a wpuszcza jedynie okno otwarte przez samego Blackboxa.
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
	maxRequest   = 4096
	policy       = "default-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

// Desk to czynności programu, które okno może zlecić.
type Desk struct {
	Version         string
	Directory       string // gdzie leżą nagrania, do pokazania w oknie
	Settings        *settings.Store
	Autostart       func() bool
	SetAutostart    func(bool) error
	Elevate         func(arguments ...string) error
	OpenPath        func(path string) error
	StartupSettings func() error
	OpenDriverSite  func() error
	OpenApps        func() error
	StartInstalled  func() error // uruchamia zainstalowany program, który zastąpi ten
	Sensors         *helper.Manager
	Tuning          *tune.Manager
	Boost           *boost.Boost
	Stress          *stress.Manager
	Cooling         *cooling.Manager
	OpenScreen      func(address string) error // ekran ustawień systemu z listy tune.SystemScreens
	Stop            func()
}

type Server struct {
	Secret string // zna go tylko ten użytkownik, z pliku w jego katalogu
	Port   int

	box       *box.Box
	desk      Desk
	session   string
	listener  net.Listener
	mutex     sync.Mutex
	tickets   map[string]time.Time
	scan      job
	care      job // zadania z Maintenance
	watch     *meter.Watch
	storage   optimize.Storage
	finder    optimize.Finder
	speed     disks.Speed
	queue     apps.Queue
	updates   updates
	play      job // jednorazowy pomiar FPS
	playStop  atomic.Bool
	hunt      job // nagranie freeze'a
	huntStop  chan struct{}
	huntMutex sync.Mutex
	batch     job // programy instalowane przez proces administratora
	fresh     *fresh.Runner
	packing   packing

	logMutex  sync.Mutex // dziennik systemu czyta naraz tylko jedno pytanie
	logGroups []eventlog.Group
	logCut    bool
	logDays   int
	logRead   time.Time
}

func Listen(box *box.Box, desk Desk) (*Server, error) {
	// Stały port pozwala oknu pamiętać ustawienia, ale gdy jest zajęty, wystarczy dowolny.
	listener, err := net.Listen("tcp4", usualAddress)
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
	server.prepareApps()
	server.storage.Directory = desk.Directory
	return server, nil
}

// read odczytuje krótką odpowiedź okna. Długość jest ograniczona, bo okno nigdy nie wysyła niczego dużego.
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

// Serve działa do zamknięcia programu.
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
		// Obca strona mogłaby podszyć się pod ten adres własną nazwą domeny.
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

// Ticket to jednorazowa wejściówka. Adres okna widać na liście procesów, więc nie może w nim być stałego hasła.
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

// Place dodaje do adresu wejścia widok, który ma się otworzyć.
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

// anchor przepuszcza tylko nazwę widoku, żeby adres wejścia nie mógł prowadzić nigdzie indziej.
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
