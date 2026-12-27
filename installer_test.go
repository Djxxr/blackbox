package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"blackbox/internal/setup"
	"blackbox/internal/update"
)

// The full way of installing changes the system, so it runs only on clear request, e.g. in a container or in Wine.
func TestInstallUpdateRemove(t *testing.T) {
	if os.Getenv("BLACKBOX_TEST_SETUP") == "" {
		t.Skip("set BLACKBOX_TEST_SETUP=1")
	}
	if err := setupAsAdmin(setup.CommandInstall, nil); err != nil {
		t.Fatal(err)
	}
	program, _ := setup.Program()
	if _, err := os.Stat(program); err != nil || setup.Now().Version != version || setup.Now().Here {
		t.Fatal(err, setup.Now())
	}

	public, private, _ := ed25519.GenerateKey(nil)
	update.Key = base64.StdEncoding.EncodeToString(public)
	defer func() { update.Key = "" }()
	content := []byte("new version")
	sum := sha256.Sum256(content)
	directory := t.TempDir()
	path, description := filepath.Join(directory, "file"), filepath.Join(directory, "description")
	put := func(number string, content []byte) {
		signed, _ := update.Sign(update.Release{Version: number, Files: map[string]update.File{runtime.GOOS: {Size: 11, SHA256: hex.EncodeToString(sum[:])}}}, private)
		os.WriteFile(description, signed, 0o600)
		os.WriteFile(path, content, 0o600)
	}
	installed := func() string { text, _ := os.ReadFile(program); return string(text) }
	put("99.0.0", []byte("podmieniona"))
	if setupAsAdmin(setup.CommandUpdate, []string{path, description}) == nil || installed() == "podmieniona" {
		t.Fatal("a swapped file was installed")
	}
	put("0.1.0", content)
	if setupAsAdmin(setup.CommandUpdate, []string{path, description}) == nil {
		t.Fatal("went back to an old version")
	}
	put("99.0.0", content)
	if err := setupAsAdmin(setup.CommandUpdate, []string{path, description}); err != nil || installed() != "new version" || setup.Now().Version != "99.0.0" {
		t.Fatal(err, setup.Now())
	}
	if err := setupAsAdmin(setup.CommandRemove, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(program); err == nil || setup.Now().Version != "" {
		t.Error("something was left", setup.Now())
	}
	if _, err := os.Stat(filepath.Dir(program)); err == nil && runtime.GOOS == "windows" {
		t.Error("the folder was left")
	}
}
