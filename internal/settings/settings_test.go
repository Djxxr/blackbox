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
	os.WriteFile(filepath.Join(directory, file), []byte("{broken"), 0o600)
	if again, err := Open(directory); err == nil || again.Get() != Default() {
		t.Fatal("a damaged file should give default settings and an error for the log")
	}
}
