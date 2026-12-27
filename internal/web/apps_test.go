package web

import (
	"net/http"
	"net/http/cookiejar"
	"runtime"
	"strings"
	"testing"
	"time"

	"blackbox/internal/apps"
)

// The whole way through the administrator process: approval, reports on each program and the end. The packages don't exist, so nothing gets installed.
func TestAppsThroughTheAdministrator(t *testing.T) {
	managers := apps.Managers()
	if runtime.GOOS == "windows" || len(managers) == 0 {
		t.Skip("no package manager")
	}
	server, address := serve(t)
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	get(t, window, address+"/enter?ticket="+server.Ticket(), nil)

	for _, bad := range []string{`{"operation":"format","apps":[{"id":"a","source":"apt"}]}`, `{"operation":"install","apps":[{"id":"--help","source":"apt"}]}`, `{"operation":"install","apps":[]}`} {
		if code, _ := post(t, window, address+"/api/apps/do", bad, nil); code == 200 {
			t.Error("accepted", bad)
		}
	}
	server.desk.Elevate = func(arguments ...string) error {
		if arguments[0] != apps.Command || len(arguments) != 6 {
			t.Error(arguments)
		}
		if hand(server.Port, "guessing", "apps", report{Index: 0, Status: apps.Done}) == nil {
			t.Error("a foreign token worked")
		}
		go RunApps(server.Port, arguments[2], arguments[3], arguments[4:])
		return nil
	}
	source := managers[0]
	if code, body := post(t, window, address+"/api/apps/do", `{"operation":"install","once":true,"apps":[{"id":"blackbox-missing-1","source":"`+source+`"},{"id":"blackbox-missing-2","source":"`+source+`"}]}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	for deadline := time.Now().Add(90 * time.Second); server.queue.Busy(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the queue stands still")
		}
	}
	for _, task := range server.queue.Tasks() {
		if task.Status != apps.Failed || task.Problem == "" {
			t.Errorf("%+v", task)
		}
		t.Log(task.Problem)
	}
}

func TestFreshRefusesForeignPaths(t *testing.T) {
	server, address := serve(t)
	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	get(t, window, address+"/enter?ticket="+server.Ticket(), nil)
	for path, body := range map[string]string{
		"save": `{"target":"/etc"}`, "load": `"/etc/passwd"`, "pick": `[{"id":"--force"}]`, "start": `{"steps":[0]}`,
	} {
		if code, _ := post(t, window, address+"/api/fresh/"+path, body, nil); code == 200 {
			t.Error("accepted", path)
		}
	}
	if code, body := get(t, window, address+"/api/fresh", nil); code != 200 || strings.Contains(body, "null") {
		t.Error(code, body)
	}
}
