package optimize

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fill(t *testing.T, path string, size int, first byte) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	content := make([]byte, size)
	content[0], content[size/2] = first, first
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTwins(t *testing.T) {
	root := t.TempDir()
	fill(t, root+"/a/film.mp4", 2<<20, 1)
	fill(t, root+"/b/film kopia.mp4", 2<<20, 1)
	fill(t, root+"/b/inny.mp4", 2<<20, 2)
	fill(t, root+"/c/male.txt", 1000, 1)
	fill(t, root+"/c/male2.txt", 1000, 1)
	fill(t, root+"/node_modules/film.mp4", 2<<20, 1)
	os.Link(root+"/a/film.mp4", root+"/a/twardy link.mp4")
	// The same beginning and end, a different middle.
	content, _ := os.ReadFile(root + "/a/film.mp4")
	content[1<<20-5] = 9
	os.WriteFile(root+"/b/podobny.mp4", content, 0o644)

	var finder Finder
	if err := finder.Start(root); err != nil {
		t.Fatal(err)
	}
	for finder.State().Running {
		time.Sleep(5 * time.Millisecond)
	}
	state := finder.State()
	if len(state.Groups) != 1 || len(state.Groups[0].Files) != 2 || state.Wasted != 2<<20 {
		t.Fatalf("%+v", state)
	}
	first, second := state.Groups[0].Files[0].Path, state.Groups[0].Files[1].Path
	trashed := []string{}
	put := func(path string) error { trashed = append(trashed, path); return os.Remove(path) }
	if _, err := finder.Remove([]string{first, second}, put); err == nil || len(trashed) != 0 {
		t.Error("zniknęły wszystkie kopie")
	}
	if _, err := finder.Remove([]string{filepath.Join(root, "b", "inny.mp4")}, put); err == nil || len(trashed) != 0 {
		t.Error("usunięto coś spoza listy")
	}
	fill(t, second, 2<<20, 7) // changed after comparing
	os.Chtimes(second, time.Now(), time.Now().Add(time.Hour))
	if _, err := finder.Remove([]string{first}, put); err == nil || len(trashed) != 0 {
		t.Error("ostatnia prawdziwa kopia trafiła do kosza")
	}
}

func TestStorageRemovesOnlyWhatItMay(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"games/duza", "games/mala", "filmy/film"} {
		path := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		file, _ := os.Create(path)
		block := make([]byte, 1<<20)
		size := 120
		if strings.HasSuffix(name, "mala") {
			size = 5
		}
		for range size {
			file.Write(block)
		}
		file.Close()
	}
	storage := Storage{Directory: t.TempDir()}
	storage.run(t.Context(), root)
	before := storage.State()
	if len(before.Root.Children) != 2 || !before.Root.Children[0].Children[0].File || before.Since != (time.Time{}) {
		t.Fatalf("%+v", before.Root)
	}
	put := func(path string) error {
		if strings.HasSuffix(path, "mala") {
			return errors.New("zajęty")
		}
		return nil
	}
	if storage.Remove("/etc", put) == nil || storage.Remove(filepath.Join(root, "games", "mala"), put) == nil {
		t.Error("przyjęto złe miejsce")
	}
	if err := storage.Remove(filepath.Join(root, "games", "duza"), put); err != nil {
		t.Fatal(err)
	}
	after := storage.State()
	if lost := before.Root.Size - after.Root.Size; lost < 119<<20 || lost > 121<<20 {
		t.Error("sumy się nie zgadzają", lost)
	}

	// The second scan a day later: the films have grown.
	scans := filepath.Join(storage.Directory, scansFile)
	content, _ := os.ReadFile(scans)
	old := strings.Replace(string(content), time.Now().Format("2006-01-02"), "2020-01-01", 1)
	os.WriteFile(scans, []byte(old), 0o600)
	os.Mkdir(root+"/filmy/nowe", 0o755)
	file, _ := os.Create(root + "/filmy/nowe/a")
	for range 150 {
		file.Write(make([]byte, 1<<20))
	}
	file.Close()
	storage.run(t.Context(), root)
	if state := storage.State(); len(state.Grown) != 1 || !strings.HasSuffix(filepath.ToSlash(state.Grown[0].Path), "filmy/nowe") || state.Since.Year() != 2020 {
		t.Errorf("%+v %v", state.Grown, state.Since)
	}
}

func TestSystemIsKept(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, path := range keptPlaces()[:3] {
		if !keeps(keptPlaces(), strings.TrimSuffix(path, wholeMark)) {
			t.Error(path)
		}
	}
	for path, want := range map[string]bool{home: true, filepath.Dir(home): true, filepath.Join(home, "Downloads", "film.mp4"): false, filepath.Join(home, "Downloads"): true} {
		if filepath.Dir(home) == path && path == "/" || keeps(keptPlaces(), path) == want {
			continue
		}
		t.Error(path)
	}
}
