package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsSurviveRestartAndRefuseNonsense(t *testing.T) {
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil || store.Get() != Default() {
		t.Fatal(store.Get(), err)
	}
	if deep := store.Get(); deep.Smart || deep.Dumps || deep.Boot {
		t.Fatal("deeper access has to be off by default")
	}
	next := Default()
	next.Interval, next.Window = 5, false
	if err := store.Set(next); err != nil {
		t.Fatal(err)
	}
	if again, _ := Open(directory); again.Get() != next {
		t.Fatalf("%+v", again.Get())
	}
	next.Interval = 1
	if store.Set(next) == nil || store.Get().Interval != 5 {
		t.Fatal("a value from outside the list was accepted")
	}
	next = store.Get()
	for _, wrong := range []string{"", "red", "#FFF", "#ffffff;}body{", "url(x)"} { // it ends up in the style of the window
		if next.Accent = wrong; store.Set(next) == nil {
			t.Errorf("%q was accepted as a color", wrong)
		}
	}
	next = store.Get()
	if next.Menu = "everything"; store.Set(next) == nil {
		t.Error("an unknown menu was accepted")
	}
	os.WriteFile(filepath.Join(directory, file), []byte(`{"interval":5,"language":"en","mode":"full"}`), 0o600)
	if old, err := Open(directory); err != nil || old.Get().Accent != Default().Accent || !old.Get().Intro || !old.Get().Warmth {
		t.Error("settings from an older version lost the look", err)
	}
	os.WriteFile(filepath.Join(directory, file), []byte("{broken"), 0o600)
	if again, err := Open(directory); err == nil || again.Get() != Default() {
		t.Fatal("a damaged file should give default settings and an error for the log")
	}
}
