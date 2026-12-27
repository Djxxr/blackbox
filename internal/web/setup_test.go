package web

import (
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The window of the previous version gets into the new one with its pass: once, right after the update and only with this pass.
func TestWindowStaysAfterUpdate(t *testing.T) {
	server, address := serve(t)
	server.desk.Directory = t.TempDir()
	started := 0
	server.desk.StartInstalled = func() error { started++; return nil }
	pass := strings.Repeat("A", 26)
	if err := server.handOver(pass); err != nil || started != 1 {
		t.Fatal(err, started)
	}
	path := filepath.Join(server.desk.Directory, handover)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := get(t, http.DefaultClient, address+"/enter?ticket="+pass, nil); code != http.StatusForbidden {
		t.Error("the old version let the pass in")
	}
	if left := takeOver(server.desk.Directory); left.Pass != pass || left.Port != server.Port {
		t.Errorf("%+v", left)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the pass stayed on the disk")
	}
	os.WriteFile(path, content, 0o600)
	server.listener.Close()
	http.DefaultClient.CloseIdleConnections()
	fresh, err := Listen(server.box, server.desk) // the new version
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.listener.Close()
	go fresh.Serve()
	enter := func(pass string) int {
		jar, _ := cookiejar.New(nil)
		code, _ := get(t, &http.Client{Jar: jar}, address+"/enter?ticket="+pass, nil)
		return code
	}
	if enter(strings.Repeat("B", 26)) != http.StatusForbidden || enter(pass) != http.StatusOK || enter(pass) != http.StatusForbidden {
		t.Error("the pass should work once")
	}
	os.WriteFile(path, content, 0o600)
	long := time.Now().Add(-time.Hour)
	os.Chtimes(path, long, long)
	if left := takeOver(server.desk.Directory); left.Pass != "" {
		t.Error("an old pass worked")
	}
}
