package web

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"blackbox/internal/boost"
	"blackbox/internal/box"
	"blackbox/internal/helper"
	"blackbox/internal/maintain"
	"blackbox/internal/process"
	"blackbox/internal/sensors"
	"blackbox/internal/settings"
	"blackbox/internal/shell"
	"blackbox/internal/stress"
	"blackbox/internal/tune"
)

func serve(t *testing.T) (*Server, string) {
	t.Helper()
	directory := t.TempDir()
	choices, _ := settings.Open(directory)
	opened, err := box.Open(directory, choices)
	if err != nil {
		t.Fatal(err)
	}
	elevate := func(...string) error { return shell.ErrDeclined }
	tuning, err := tune.Open(directory, elevate)
	if err != nil {
		t.Fatal(err)
	}
	booster, err := boost.Open(directory, boost.System{Plan: func() string { return "" }, Protected: process.Protected})
	if err != nil {
		t.Fatal(err)
	}
	stability, err := stress.Open(directory, stress.System{Memory: stress.Memory, Booted: stress.Booted, Sensors: func() ([]sensors.Reading, time.Time) { return nil, time.Now() },
		Hurry: func(bool) {}, Hardware: func(time.Time, time.Time) (int, int) { return 0, 0 },
		Launch: func(string, int, int) *exec.Cmd { return exec.Command("no-such-thing") }})
	if err != nil {
		t.Fatal(err)
	}
	server, err := Listen(opened, Desk{
		Stress: stability,
		Tuning: tuning, Boost: booster, OpenScreen: func(string) error { return nil },
		Settings: choices, Directory: directory, Autostart: func() bool { return false }, SetAutostart: func(bool) error { return nil },
		Elevate: func(...string) error { return shell.ErrDeclined }, OpenPath: func(string) error { return nil },
		Sensors: &helper.Manager{Version: "test", Elevate: func(...string) error { return shell.ErrDeclined }, Declined: shell.ErrDeclined},
	})
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve()
	t.Cleanup(func() {
		server.listener.Close()
		http.DefaultClient.CloseIdleConnections() // the next test will get the same port
	})
	return server, "http://127.0.0.1:" + strconv.Itoa(server.Port)
}

func get(t *testing.T, client *http.Client, address string, change func(*http.Request)) (int, string) {
	t.Helper()
	request, _ := http.NewRequest("GET", address, nil)
	if change != nil {
		change(request)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

func TestOnlyTheOwnWindowGetsIn(t *testing.T) {
	server, address := serve(t)
	stranger := &http.Client{}
	for _, path := range []string{"/", "/api/now", "/api/state", "/enter?ticket=guessing", "/enter"} {
		if code, _ := get(t, stranger, address+path, nil); code != http.StatusForbidden {
			t.Errorf("%s: a stranger got %d", path, code)
		}
	}
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	ticket := server.Ticket()
	if code, body := get(t, window, address+"/enter?ticket="+ticket, nil); code != 200 || !strings.Contains(body, "<html") {
		t.Fatal(code, body)
	}
	if code, _ := get(t, window, address+"/api/now", nil); code != 200 {
		t.Fatal(code)
	}
	if code, _ := get(t, stranger, address+"/enter?ticket="+ticket, nil); code != http.StatusForbidden {
		t.Fatal("the ticket worked a second time")
	}
	// A page from the internet that swapped its address for 127.0.0.1.
	if code, _ := get(t, window, address+"/api/now", func(r *http.Request) { r.Host = "bad.site:" + strconv.Itoa(server.Port) }); code == 200 {
		t.Fatal("a foreign address was let in")
	}
	if code, _ := get(t, window, address+"/api/now", func(r *http.Request) { r.Header.Set("Origin", "https://bad.site") }); code == 200 {
		t.Fatal("a foreign page was let in")
	}
	for _, query := range []string{"", "?from=5&to=1&count=10", "?from=0&to=1&count=999999", "?from=a&to=b&count=1"} {
		if code, _ := get(t, window, address+"/api/tape"+query, nil); code != http.StatusBadRequest {
			t.Errorf("%q: %d", query, code)
		}
	}
}

// A fresh Blackbox has nothing yet. The window then gets empty lists, because on null it would stop drawing.
func TestEmptyBoxAnswersWithEmptyLists(t *testing.T) {
	server, address := serve(t)
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	get(t, window, address+"/enter?ticket="+server.Ticket(), nil)
	for path, lists := range map[string][]string{
		"/api/tape?from=0&to=9999999999999&count=3": {"episodes", "marks"},
		"/api/moment?from=0&to=9999999999999":       {"procs"},
		"/api/changes?from=0&to=9999999999999":      {"changes", "marks"},
		"/api/issues?from=0&to=9999999999999":       {"issues"},
		"/api/sensors?from=0&to=9999999999999":      {"tracks"},
		"/api/parts":                                {"readings"},
		"/api/tune":                                 {"history"},
		"/api/network?from=0&to=9999999999999":      {"episodes"},
		"/api/stability":                            {"results"},
		"/api/boost":                                {"games", "usage"},
		"/api/slowdown":                             {"checks", "culprits", "causes", "steps"},
	} {
		code, body := get(t, window, address+path, nil)
		for _, list := range lists {
			if code != 200 || !strings.Contains(body, `"`+list+`":[]`) {
				t.Errorf("%s: %d %s", path, code, body)
			}
		}
	}
}

func TestReportOfUnknownIssueIsRefused(t *testing.T) {
	server, address := serve(t)
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	get(t, window, address+"/enter?ticket="+server.Ticket(), nil)
	if code, _ := get(t, window, address+"/api/report?from=0&to=1&id=nie-ma", nil); code != http.StatusNotFound {
		t.Fatal(code)
	}
}

func post(t *testing.T, client *http.Client, address, body string, change func(*http.Request)) (int, string) {
	t.Helper()
	request, _ := http.NewRequest("POST", address, strings.NewReader(body))
	if change != nil {
		change(request)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	content, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(content)
}

func TestSettingsChangeOnlyWhatWasSent(t *testing.T) {
	server, address := serve(t)
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	get(t, window, address+"/enter?ticket="+server.Ticket(), nil)
	if code, body := post(t, window, address+"/api/settings", `{"smart":true}`, nil); code != 200 || !strings.Contains(body, `"interval":2`) || !server.desk.Settings.Get().Smart {
		t.Fatal(code, body)
	}
	if code, _ := post(t, window, address+"/api/settings", `{"interval":99}`, nil); code == 200 || server.desk.Settings.Get().Interval != 2 {
		t.Fatal("a bad value was accepted")
	}
	if code, _ := post(t, window, address+"/api/erase", `false`, nil); code != http.StatusBadRequest {
		t.Fatal("the history was deleted without confirmation")
	}
	if code, _ := post(t, window, address+"/api/open", `"/etc"`, nil); code != http.StatusForbidden {
		t.Fatal("a foreign folder was opened")
	}
	if code, _ := post(t, &http.Client{}, address+"/api/settings", `{}`, nil); code != http.StatusForbidden {
		t.Fatal("a stranger changed the settings")
	}
}

func TestDeepScanNeedsConsentAndItsOwnToken(t *testing.T) {
	server, address := serve(t)
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	get(t, window, address+"/enter?ticket="+server.Ticket(), nil)
	if code, _ := post(t, window, address+"/api/deep", "", nil); code != http.StatusBadRequest {
		t.Fatal("the scan started without any source turned on")
	}
	post(t, window, address+"/api/settings", `{"boot":true}`, nil)
	used := make(chan string, 1)
	server.desk.Elevate = func(arguments ...string) error { used <- arguments[2]; return nil }
	post(t, window, address+"/api/deep", "", nil)
	token := <-used
	deliver := func(token string) int {
		code, _ := post(t, &http.Client{}, address+"/cli/deep", `{"time":"2026-12-25T20:00:00Z","read":["boot"],"disks":[],"dumps":[],"boots":[]}`, func(r *http.Request) { r.Header.Set(deepHeader, token) })
		return code
	}
	if deliver("guessing") != http.StatusForbidden || deliver("") != http.StatusForbidden || deliver(token) != 200 || deliver(token) != http.StatusForbidden {
		t.Fatal("the result may be given only once and only with the right token")
	}
	if _, body := get(t, window, address+"/api/deep", nil); !strings.Contains(body, `"running":false`) || !strings.Contains(body, `"read":["boot"]`) {
		t.Fatal(body)
	}
}

// The whole way: the window asks, the "administrator" process reads and returns the result.
func TestDeepScanEndToEnd(t *testing.T) {
	server, address := serve(t)
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	get(t, window, address+"/enter?ticket="+server.Ticket(), nil)
	post(t, window, address+"/api/settings", `{"boot":true,"smart":true}`, nil)
	done := make(chan error, 1)
	server.desk.Elevate = func(arguments ...string) error {
		port, _ := strconv.Atoi(arguments[1])
		done <- SendDeep(port, arguments[2], strings.Split(arguments[3], ","))
		return nil
	}
	post(t, window, address+"/api/deep", "", nil)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	report := server.box.Deep()
	if report == nil || len(report.Read)+len(report.Problems) != 2 {
		t.Fatalf("%+v", report)
	}
}

// The whole way of a Maintenance task: one at a time, a sign of life, and a result only with the right token.
func TestMaintenanceEndToEnd(t *testing.T) {
	jobs := maintain.Jobs()
	if len(jobs) == 0 {
		t.Skip("no tools")
	}
	server, address := serve(t)
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	get(t, window, address+"/enter?ticket="+server.Ticket(), nil)
	if code, _ := post(t, window, address+"/api/maintenance", `"format"`, nil); code != http.StatusBadRequest {
		t.Fatal("an unknown task was accepted")
	}
	used := make(chan []string, 1)
	server.desk.Elevate = func(arguments ...string) error { used <- arguments; return nil }
	id := strconv.Quote(jobs[0].ID)
	if code, body := post(t, window, address+"/api/maintenance", id, nil); code != 200 {
		t.Fatal(code, body)
	}
	arguments := <-used
	if arguments[0] != maintain.Command || arguments[3] != jobs[0].ID {
		t.Fatal(arguments)
	}
	if code, _ := post(t, window, address+"/api/maintenance", id, nil); code != http.StatusConflict {
		t.Fatal("two tasks at once")
	}
	if hand(server.Port, "guessing", "pulse", 5) == nil || hand(server.Port, "guessing", "maintenance", maintain.Result{}) == nil {
		t.Fatal("a foreign token worked")
	}
	if err := hand(server.Port, arguments[2], "pulse", 40); err != nil {
		t.Fatal(err)
	}
	if _, body := get(t, window, address+"/api/maintenance", nil); !strings.Contains(body, `"percent":40`) || !strings.Contains(body, `"running":true`) {
		t.Fatal(body)
	}
	if err := hand(server.Port, arguments[2], "maintenance", maintain.Result{ID: jobs[0].ID, OK: true, Verdict: "Done."}); err != nil {
		t.Fatal(err)
	}
	if _, body := get(t, window, address+"/api/maintenance", nil); !strings.Contains(body, `"verdict":"Done."`) || !strings.Contains(body, `"running":false`) {
		t.Fatal(body)
	}
}

func TestStabilityAcceptsOnlyKnownPlans(t *testing.T) {
	server, address := serve(t)
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	get(t, window, address+"/enter?ticket="+server.Ticket(), nil)
	for _, plan := range []string{`{"parts":[],"minutes":10}`, `{"parts":["disk"],"minutes":10}`, `{"parts":["cpu"],"minutes":100000}`} {
		if code, _ := post(t, window, address+"/api/stability", plan, nil); code == 200 {
			t.Error("accepted", plan)
		}
	}
	if code, body := post(t, window, address+"/api/stability/stop", "true", nil); code != 200 {
		t.Error("stopping nothing shouldn't be an error", code, body)
	}
	if code, _ := post(t, window, address+"/api/stability/screen", `{"wrong":5}`, nil); code != 200 {
		t.Error(code)
	}
	if _, body := get(t, window, address+"/api/stability", nil); !strings.Contains(body, `"results":[]`) {
		t.Error("a message without a test can't make a result", body)
	}
	if code, body := get(t, window, address+"/api/connections", nil); code != 200 || !strings.Contains(body, `"limit"`) {
		t.Error(code, body)
	}
}

func TestProgramsAndScreensAreChecked(t *testing.T) {
	server, address := serve(t)
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	get(t, window, address+"/enter?ticket="+server.Ticket(), nil)
	if code, body := get(t, window, address+"/api/programs", nil); code != 200 || !strings.Contains(body, `"count":`) {
		t.Fatal(code, body)
	}
	if code, _ := post(t, window, address+"/api/programs", `{"name":"no-such-thing","action":"force"}`, nil); code != 200 {
		t.Error("a program that is already closed isn't an error")
	}
	if code, _ := post(t, window, address+"/api/screen", `"https://bad.site"`, nil); code != http.StatusForbidden {
		t.Error("a foreign address was opened")
	}
	if code, _ := post(t, window, address+"/api/tune", `[{"id":"anything","value":"on"}]`, nil); code == 200 {
		t.Error("a setting from outside the list was accepted")
	}
	if code, body := get(t, window, address+"/api/check", nil); code != 200 {
		t.Error(code, body)
	}
}

func TestCommandsNeedTheSecret(t *testing.T) {
	_, address := serve(t)
	for _, path := range []string{"/cli/stop", "/cli/ticket"} {
		response, err := http.Post(address+path, "", nil)
		if err != nil || response.StatusCode != http.StatusForbidden {
			t.Fatal(path, response.StatusCode, err)
		}
	}
}

func TestEntranceLeadsOnlyToViews(t *testing.T) {
	for place, want := range map[string]string{
		"": "", "issues": "#issues", "system/sensors": "#system/sensors", "https://bad.site": "", "//bad.site": "", "issues\r\nX: y": "",
	} {
		if got := anchor(place); got != want {
			t.Errorf("%q: %q", place, got)
		}
	}
	if got := Place("http://127.0.0.1:1/enter?ticket=A", "system/sensors"); got != "http://127.0.0.1:1/enter?ticket=A&place=system%2Fsensors" {
		t.Error(got)
	}
}
