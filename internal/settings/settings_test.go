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
		t.Fatal("głębszy dostęp musi być domyślnie wyłączony")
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
		t.Fatal("przyjęto wartość spoza listy")
	}
	os.WriteFile(filepath.Join(directory, file), []byte("{zepsute"), 0o600)
	if again, err := Open(directory); err == nil || again.Get() != Default() {
		t.Fatal("uszkodzony plik ma dać ustawienia domyślne and błąd do dziennika")
	}
}
