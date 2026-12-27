package optimize

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeWindows puts the layout of Windows folders on the disk, so that it can be checked on any system.
func fakeWindows(t *testing.T) (windowsLayout, func(path string, megabytes int)) {
	root := t.TempDir()
	in := func(parts ...string) string { return filepath.Join(append([]string{root}, parts...)...) }
	home := in("Users", "ja")
	layout := windowsLayout{root: root + string(filepath.Separator), windows: in("Windows"), programs: in("Program Files"), programs86: in("Program Files (x86)"), shared: in("ProgramData"),
		home: home, local: filepath.Join(home, "AppData", "Local"), roaming: filepath.Join(home, "AppData", "Roaming"), volumes: []string{root + string(filepath.Separator)}}
	return layout, func(path string, megabytes int) {
		t.Helper()
		full := in(strings.Split(path, "/")...)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, make([]byte, megabytes<<20), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const local = "Users/ja/AppData/Local/"

func scanFake(t *testing.T, layout windowsLayout) *Storage {
	t.Helper()
	storage := &Storage{labels: windowsLabels(layout)}
	storage.run(t.Context(), strings.TrimRight(layout.root, `\/`))
	if storage.State().Root == nil {
		t.Fatal("no scan")
	}
	return storage
}

func TestLabelsKnowWhoseItIs(t *testing.T) {
	layout, _ := fakeWindows(t)
	known := windowsLabels(layout)
	for path, want := range map[string]Kind{
		"Windows": System, "Windows/System32/drivers": System, "Windows/WinSxS": System, "Windows.old": System, "pagefile.sys": System,
		"Program Files": Hub, "Program Files/Steam": Program, "Program Files/Steam/bin": Program, "Program Files/Common Files": System, "Program Files/WindowsApps/x": System,
		"ProgramData/Package Cache/x": System, "ProgramData/Epic": Data,
		"Users": Hub, "Users/ja": Hub, "Users/ja/Downloads": Yours, "Users/ja/Downloads/film.mp4": Yours, "Users/ja/.vscode": Data,
		local + "FiveM": Data, local + "FiveM/FiveM.app/data/server-cache-priv": Cache, local + "FiveM/FiveM.app/data/game-storage": Data, local + "FiveM/FiveM.app/data/cache/game": Data, local + "FiveM/FiveM.app/data/nui-storage": Data,
		local + "NVIDIA": Data, local + "NVIDIA/DXCache": Cache, local + "NVIDIA/DXCache/a": Cache, local + "wsl/x": Data, local + "Programs/cursor": Program, local + "Microsoft/Windows": System,
		local + "BraveSoftware/Brave-Browser/User Data/Default/Cache/Cache_Data": Cache, local + "BraveSoftware/Brave-Browser/User Data/Default/History": Data,
		"SteamLibrary/steamapps": Hub, "SteamLibrary/steamapps/common/Rust": Program, "SteamLibrary/steamapps/shadercache": Cache, "SteamLibrary/steamapps/common/Rust/cache": Program,
		"Old/Cache_Data": Unknown, "Old": Unknown, "Program Files/Gra/Code Cache": Program,
	} {
		full := filepath.Join(layout.root, filepath.FromSlash(path))
		var above Label
		steps := strings.Split(path, "/")
		for i := range steps { // the scan goes down the same way
			above, _ = known.of(filepath.Join(layout.root, filepath.Join(steps[:i+1]...)), above)
		}
		if above.Kind != want {
			t.Errorf("%s: %q, should be %q", full, above.Kind, want)
		}
	}
}

func TestWebCacheBelongsToItsProgram(t *testing.T) {
	for path, want := range map[string]string{
		"Local/BraveSoftware/Brave-Browser/User Data/Profile 2/Cache/Cache_Data": "Brave", "Roaming/discord/Code Cache": "Discord", "Roaming/Slack/Partitions/persist_x/Cache/Cache_Data": "Slack",
		"Local/Packages/Claude_pzs8/LocalCache/Roaming/Claude/GPUCache": "Claude", "Local/Packages/SpotifyAB.SpotifyMusic_zp/LocalCache/Spotify/Browser/Default/Code Cache": "Spotify", "Local/Steam/htmlcache/Cache/Cache_Data": "Steam",
	} {
		if got := web(filepath.Join(string(filepath.Separator), filepath.FromSlash(path))); got.title != want {
			t.Errorf("%s: %s, should be %s", path, got.title, want)
		}
	}
}

func TestFreeingTakesOnlyCache(t *testing.T) {
	layout, put := fakeWindows(t)
	put(local+"NVIDIA/DXCache/a.nvph", 90)
	put(local+"NVIDIA/DXCache/b.nvph", 40)
	put(local+"FiveM/FiveM.app/data/server-cache-priv/auta.rpf", 150)
	put(local+"FiveM/FiveM.app/data/cache/browser/x", 5)
	put(local+"FiveM/FiveM.app/data/game-storage/gra.rpf", 120)
	put(local+"Discord/Cache/Cache_Data/x", 30)
	put("Windows/System32/duzy.dll", 110)
	put("Program Files/Gra/gra.pak", 130)
	put("Users/ja/Downloads/film.mp4", 140)
	storage := scanFake(t, layout)
	state := storage.State()
	if len(state.Spares) != 3 || state.Spares[0].ID != "fivem" || state.Spares[0].Size>>20 != 155 || state.Spares[1].ID != "nvidia-shaders" {
		t.Fatalf("%+v", state.Spares)
	}
	for kind, want := range map[Kind]int64{System: 110, Program: 130, Yours: 140, Cache: 315, Data: 120} {
		if got := state.Kinds[kind] >> 20; got != want {
			t.Errorf("%s: %d MB, should be %d", kind, got, want)
		}
	}

	if state.Root.Free != state.Kinds[Cache] {
		t.Error("can be freed by the tree", state.Root.Free, "and by the kinds", state.Kinds[Cache])
	}
	trashed := []string{}
	refuse := false
	bin := func(path string) error {
		if refuse {
			return errors.New("the bin refused")
		}
		trashed = append(trashed, path)
		return os.RemoveAll(path)
	}
	at := func(path string) string { return filepath.Join(layout.root, filepath.FromSlash(path)) }
	for _, path := range []string{"Windows", "Windows/System32", "Windows/System32/duzy.dll", "Program Files", "Program Files/Gra", "Users/ja/AppData", "Users/ja/AppData/Local", "Users/ja"} {
		if storage.Remove(at(path), bin) == nil {
			t.Error("it could be deleted", path)
		}
	}
	if len(trashed) != 0 {
		t.Fatal(trashed)
	}
	if _, err := storage.Free([]string{"fivem", "../../Windows"}, func() map[string]bool { return nil }, bin); err == nil {
		t.Error("an unknown cache was accepted")
	}

	// FiveM is running, so it stays. NVIDIA goes.
	result, err := storage.Free([]string{"fivem", "nvidia-shaders"}, func() map[string]bool { return map[string]bool{"fivem": true} }, bin)
	if err != nil || result.Freed>>20 != 130 || len(result.Failures) != 1 || !strings.Contains(result.Failures[0], "close") {
		t.Fatalf("%+v %v", result, err)
	}
	if entries, err := os.ReadDir(at(local + "NVIDIA/DXCache")); err != nil || len(entries) != 0 {
		t.Error("the folder itself should stay, empty", entries, err)
	}
	if _, err := os.Stat(at(local + "FiveM/FiveM.app/data/server-cache-priv/auta.rpf")); err != nil {
		t.Error("the cache of a running program was touched")
	}

	// The bin refuses, so everything goes back to its place.
	refuse = true
	if result, _ := storage.Free([]string{"fivem"}, func() map[string]bool { return nil }, bin); result.Freed != 0 || len(result.Failures) == 0 {
		t.Errorf("%+v", result)
	}
	if _, err := os.Stat(at(local + "FiveM/FiveM.app/data/server-cache-priv/auta.rpf")); err != nil {
		t.Error("the file didn't come back after the bin refused")
	}
	if entries, _ := os.ReadDir(at(local + "FiveM/FiveM.app/data")); len(entries) != 3 {
		t.Error("garbage was left", entries)
	}
	after := storage.State()
	if after.Root.Free>>20 != 185 {
		t.Error("there is still something to free after freeing", after.Root.Free>>20)
	}
	if lost := (state.Root.Size - after.Root.Size) >> 20; lost != 130 {
		t.Error("the sums don't match", lost)
	}
	if slices.ContainsFunc(after.Spares, func(one Spare) bool { return one.ID == "nvidia-shaders" }) || after.Kinds[Cache]>>20 != 185 {
		t.Errorf("%+v", after)
	}
	refuse = false
	if err := storage.Remove(at("Users/ja/Downloads/film.mp4"), bin); err != nil {
		t.Error(err)
	}
}
