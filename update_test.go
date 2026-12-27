package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"blackbox/internal/setup"
	"blackbox/internal/update"
)

// The whole way of an update, like in the window: an older version runs, finds a newer one, downloads and installs it, and the same window
// gets into the new version. It installs a program and, on Windows, trusts a certificate for a moment, so it runs only on clear request.
func TestUpdateKeepsTheWindow(t *testing.T) {
	if os.Getenv("BLACKBOX_TEST_SETUP") == "" {
		t.Skip("set BLACKBOX_TEST_SETUP=1")
	}
	directory := filepath.Join(t.TempDir(), "Jan Kowalski") // a user name with a space
	os.MkdirAll(directory, 0o700)
	public, private, _ := ed25519.GenerateKey(nil)
	listener, certificate := listen(t, directory)
	address := fmt.Sprintf("https://localhost:%d", listener.Addr().(*net.TCPAddr).Port)
	build := func(name, number string) string {
		path := filepath.Join(directory, name)
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
		flags := fmt.Sprintf("-X main.version=%s -X blackbox/internal/update.Address=%s/release.json -X blackbox/internal/update.Key=%s", number, address, base64.StdEncoding.EncodeToString(public))
		if output, err := exec.Command("go", "build", "-ldflags", flags, "-o", path, ".").CombinedOutput(); err != nil {
			t.Fatal(err, string(output))
		}
		return path
	}
	old, fresh := build("old", "98.0.0"), build("fresh", "99.0.0")
	content, _ := os.ReadFile(fresh)
	sum := sha256.Sum256(content)
	release, _ := update.Sign(update.Release{Version: "99.0.0", News: map[string][]string{"en": {"new"}}, Files: map[string]update.File{
		runtime.GOOS: {URL: address + "/program", Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}}}, private)
	go http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/program" {
			w.Write(content)
		} else {
			w.Write(release)
		}
	}))

	os.WriteFile(filepath.Join(directory, "pkexec"), []byte("#!/bin/sh\n[ \"$(id -u)\" = 0 ] && exec \"$@\"\nexec sudo -n \"$@\"\n"), 0o755)
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SSL_CERT_FILE", certificate)
	t.Setenv("LOCALAPPDATA", directory)
	t.Setenv("XDG_DATA_HOME", directory)
	data := filepath.Join(directory, map[string]string{"windows": "Blackbox", "linux": "blackbox"}[runtime.GOOS])
	os.MkdirAll(data, 0o700)
	if err := exec.Command(old, "run").Start(); err != nil {
		t.Fatal(err)
	}
	card := func() (now instance, err error) {
		text, err := os.ReadFile(filepath.Join(data, instanceFile))
		if err == nil {
			err = json.Unmarshal(text, &now)
		}
		return now, err
	}
	wait := func(what string, limit time.Duration, done func() bool) {
		t.Helper()
		for end := time.Now().Add(limit); !done(); time.Sleep(200 * time.Millisecond) {
			if time.Now().After(end) {
				log, _ := os.ReadFile(filepath.Join(data, logFile))
				t.Fatalf("%s: too long\n%s", what, log)
			}
		}
	}
	defer func() {
		if now, err := card(); err == nil {
			now.stop(filepath.Join(data, instanceFile))
		}
		time.Sleep(time.Second)
		if runtime.GOOS == "windows" || os.Getuid() == 0 {
			if err := setupAsAdmin(setup.CommandRemove, nil); err != nil {
				t.Error(err)
			}
		}
	}()
	var running instance
	wait("start", 40*time.Second, func() (ok bool) {
		var err error
		running, err = card()
		return err == nil && running.call("ticket", nil) == nil
	})
	first := running.Build

	jar, _ := cookiejar.New(nil)
	window := &http.Client{Jar: jar}
	base := fmt.Sprintf("http://127.0.0.1:%d", running.Port)
	var ticket struct{ Ticket string }
	if err := running.call("ticket", &ticket); err != nil {
		t.Fatal(err)
	}
	enter := func(pass string) bool {
		answer, err := window.Get(base + "/enter?ticket=" + pass)
		if err != nil {
			return false
		}
		defer answer.Body.Close()
		return answer.StatusCode == http.StatusOK
	}
	if !enter(ticket.Ticket) {
		t.Fatal("the window didn't get in")
	}
	state := func() (now struct{ Version, Fresh, Stage, Step, Failure string }) {
		if answer, err := window.Get(base + "/api/setup"); err == nil {
			defer answer.Body.Close()
			json.NewDecoder(answer.Body).Decode(&now)
		}
		return now
	}
	send := func(action string) string {
		answer, err := window.Post(base+"/api/setup", "", bytes.NewBufferString(`"`+action+`"`))
		if err != nil {
			t.Fatal(err)
		}
		defer answer.Body.Close()
		text, _ := io.ReadAll(answer.Body)
		var pass string
		if json.Unmarshal(text, &pass) != nil || answer.StatusCode != http.StatusOK {
			t.Fatal(answer.Status, string(text))
		}
		return pass
	}
	send("check")
	wait("finding", 30*time.Second, func() bool {
		now := state()
		if now.Failure != "" {
			t.Fatal(now.Failure)
		}
		return now.Fresh == "99.0.0"
	})
	pass := send("update")
	wait("updating", 90*time.Second, func() bool {
		if now := state(); now.Failure != "" {
			t.Fatal(now)
		}
		return enter(pass)
	})
	if now := state(); now.Version != "99.0.0" {
		t.Fatalf("the window sees %+v", now)
	}
	if now, err := card(); err != nil || now.Build == first || now.Port != running.Port {
		t.Error("the window would have lost its address", now.Port, running.Port, err)
	}
	if _, err := os.Stat(filepath.Join(data, "handover.json")); err == nil {
		t.Error("the pass stayed on the disk")
	}
}

// listen gives an address with a certificate that this computer trusts until the end of the test.
func listen(t *testing.T, directory string) (net.Listener, string) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	serial := big.NewInt(time.Now().UnixNano())
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "Blackbox test"}, DNSNames: []string{"localhost"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	raw, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "certificate.pem")
	os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw}), 0o600)
	if runtime.GOOS == "windows" {
		if output, err := exec.Command("certutil", "-addstore", "-f", "Root", path).CombinedOutput(); err != nil {
			t.Fatal(err, string(output))
		}
		t.Cleanup(func() { exec.Command("certutil", "-delstore", "Root", fmt.Sprintf("%x", serial)).Run() })
	}
	listener, err := tls.Listen("tcp4", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{raw}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener, path
}
