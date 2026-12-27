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
	"strings"
	"testing"
)

func TestOnlySignedAndWhole(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(nil)
	Key = base64.StdEncoding.EncodeToString(public)
	defer func() { Key, Address = "", "" }()
	program := bytes.Repeat([]byte("new"), 1000)
	sum := sha256.Sum256(program)
	served := program
	var description []byte
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/description" {
			w.Write(description)
			return
		}
		w.Write(served)
	}))
	defer server.Close()
	old := client
	client = server.Client()
	defer func() { client = old }()
	Address = server.URL + "/description"
	release := Release{Version: "1.2.0", Files: map[string]File{runtime.GOOS: {server.URL + "/file", int64(len(program)), hex.EncodeToString(sum[:])}}}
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
		t.Error("a different file")
	}
	served = append(bytes.Clone(program[:len(program)-1]), 'x')
	if path, err := Download(t.Context(), got, t.TempDir(), func(int) {}); err == nil {
		t.Error("a swapped file passed", path)
	}
	description = bytes.Replace(description, []byte("1.2.0"), []byte("9.2.0"), 1)
	if _, _, err := Check(t.Context()); err == nil {
		t.Error("a changed description passed")
	}
	_, other, _ := ed25519.GenerateKey(nil)
	description, _ = Sign(release, other)
	if _, _, err := Check(t.Context()); err == nil {
		t.Error("a foreign signature passed")
	}
	Address = "http://example.com/x"
	if _, _, err := Check(t.Context()); err == nil {
		t.Error("an address without https passed")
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
		t.Error("an ordinary build has an address")
	}
	if _, _, err := Check(t.Context()); err == nil {
		t.Error("it checked without an address")
	}
}

func TestCodeLeadsOnlyToTheProject(t *testing.T) {
	defer func(home, commit string) { Home, Commit = home, commit }(Home, Commit)
	old, fresh := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, one := range [][4]string{
		{"", old, fresh, ""}, {"http://x", old, fresh, ""}, {"https://x/y", old, fresh, "https://x/y/compare/" + old + "..." + fresh},
		{"https://x/y", "", fresh, "https://x/y/tree/" + fresh}, {"https://x/y", old, "../../evil", "https://x/y"}, {"https://x/y", old, "", "https://x/y"},
	} {
		Home, Commit = one[0], one[1]
		if got := Code(Release{Commit: one[2]}); got != one[3] {
			t.Errorf("%q: %q", one, got)
		}
	}
}
