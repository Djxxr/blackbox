package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"testing"
)

func TestOnlySignedAndWhole(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(nil)
	Key = base64.StdEncoding.EncodeToString(public)
	defer func() { Key, Address = "", "" }()
	program := bytes.Repeat([]byte("nowy"), 1000)
	sum := sha256.Sum256(program)
	served := program
	var description []byte
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/opis" {
			w.Write(description)
			return
		}
		w.Write(served)
	}))
	defer server.Close()
	old := client
	client = server.Client()
	defer func() { client = old }()
	Address = server.URL + "/opis"
	release := Release{Version: "1.2.0", Files: map[string]File{runtime.GOOS: {server.URL + "/plik", int64(len(program)), hex.EncodeToString(sum[:])}}}
	description, _ = Sign(release, private)
	got, raw, err := Check(context.Background())
	if err != nil || got.Version != "1.2.0" || !bytes.Equal(raw, description) {
		t.Fatal(got, err)
	}
	last := 0
	path, err := Download(t.Context(), got, t.TempDir(), func(percent int) { last = percent })
	if err != nil || last != 100 {
		t.Fatal(err, last)
	}
	if content, _ := os.ReadFile(path); !bytes.Equal(content, program) {
		t.Error("inny plik")
	}
	served = append(bytes.Clone(program[:len(program)-1]), 'x')
	if path, err := Download(t.Context(), got, t.TempDir(), func(int) {}); err == nil {
		t.Error("podmieniony plik przeszedł", path)
	}
	description = bytes.Replace(description, []byte("1.2.0"), []byte("9.2.0"), 1)
	if _, _, err := Check(t.Context()); err == nil {
		t.Error("zmieniony opis przeszedł")
	}
	_, other, _ := ed25519.GenerateKey(nil)
	description, _ = Sign(release, other)
	if _, _, err := Check(t.Context()); err == nil {
		t.Error("obcy podpis przeszedł")
	}
	Address = "http://example.com/x"
	if _, _, err := Check(t.Context()); err == nil {
		t.Error("adres bez https przeszedł")
	}
}

func TestVersions(t *testing.T) {
	for _, pair := range [][2]string{{"0.10.0", "0.9.0"}, {"1.0", "0.14.3"}, {"1.0.1", "1.0"}} {
		if !Newer(pair[0], pair[1]) || Newer(pair[1], pair[0]) || Newer(pair[0], pair[0]) {
			t.Error(pair)
		}
	}
}

func TestPlainBuildConnectsNowhere(t *testing.T) {
	if Available() {
		t.Error("zwykła kompilacja ma adres")
	}
	if _, _, err := Check(t.Context()); err == nil {
		t.Error("sprawdziło bez adresu")
	}
}
