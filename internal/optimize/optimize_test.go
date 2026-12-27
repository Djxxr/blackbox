package optimize

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, path string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, 10_000), 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	os.Chtimes(path, at, at)
}

func TestCleaningTouchesOnlyOldFilesInItsPlace(t *testing.T) {
	root := t.TempDir()
	inside, outside := filepath.Join(root, "temp"), filepath.Join(root, "documents")
	write(t, filepath.Join(inside, "old/a.tmp"), 10*week)
	write(t, filepath.Join(inside, "mixed/old.tmp"), 10*week)
	write(t, filepath.Join(inside, "mixed/new.tmp"), time.Hour)
	write(t, filepath.Join(outside, "important.txt"), 100*week)
	os.Symlink(outside, filepath.Join(inside, "link"))
	_, missing := os.Lstat(filepath.Join(inside, "link")) // Wine and Windows without rights don't make links

	place := place{path: inside, older: week}
	if _, count := measure(place); count != 2 {
		t.Fatal("counted", count)
	}
	if result := clean(place); result.Count != 2 || result.Freed == 0 || result.Kept != 0 {
		t.Fatalf("%+v", result)
	}
	for path, want := range map[string]bool{
		filepath.Join(inside, "old"): false, filepath.Join(inside, "mixed/new.tmp"): true, inside: true,
		filepath.Join(outside, "important.txt"): true,
	} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s: is=%v, should be %v", path, err == nil, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(inside, "link")); missing == nil && err != nil {
		t.Error("the link should have stayed untouched")
	}
}

func TestUnknownAndDangerousPlacesAreRefused(t *testing.T) {
	if _, err := Clean("../../etc"); err == nil {
		t.Fatal("an unknown place was accepted")
	}
	for _, path := range []string{"", "temp", "/", `C:\`} {
		if _, count := measure(place{path: path}); count != 0 {
			t.Errorf("%q: %d files counted", path, count)
		}
	}
}

func TestStorageFindsWhatTakesSpace(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"games/a", "games/b", "male"} {
		write(t, filepath.Join(root, name), 0)
	}
	big := filepath.Join(root, "games/duzy.pak")
	file, _ := os.Create(big)
	block := make([]byte, 1<<20)
	for range bigFile>>20 + 1 {
		file.Write(block)
	}
	file.Close()
	var storage Storage
	ctx := t.Context()
	storage.run(ctx, root)
	state := storage.State()
	if state.Files != 4 || len(state.Root.Children) != 1 || state.Root.Children[0].Name != "games" || len(state.Biggest) != 1 || state.Biggest[0].Path != big {
		t.Fatalf("%+v", state)
	}
	if !storage.Has(filepath.Join(root, "games")) || storage.Has(filepath.Dir(root)) || storage.Has(root+"/games/../..") {
		t.Fatal("only what was in the scan may be opened")
	}
}

func TestProgramIsFoundInTheCommand(t *testing.T) {
	for command, want := range map[string]string{
		`"C:\Program Files\Steam\steam.exe" -silent`:                              "steam.exe",
		`C:\Users\ja\AppData\Local\Discord\Update.exe --processStart Discord.exe`: "Update.exe",
		`C:\Program Files\A b\c.exe /x`:                                           "c.exe",
		"/usr/bin/nm-applet --sm":                                                 "nm-applet",
	} {
		if got := programOf(command); got != want {
			t.Errorf("%s: %s", command, got)
		}
	}
}
