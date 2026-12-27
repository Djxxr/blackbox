package fresh

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"blackbox/internal/apps"
	"blackbox/internal/tune"
)

func home(t *testing.T) string {
	if runtime.GOOS == "windows" {
		t.Skip("ścieżki Linuksa")
	}
	directory := t.TempDir()
	t.Setenv("HOME", directory)
	return directory
}

func write(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func inside(t *testing.T, path string) string {
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	names := []string{}
	for _, file := range archive.File {
		names = append(names, file.Name)
	}
	return strings.Join(names, " ")
}

func TestProfileNeverHoldsSecrets(t *testing.T) {
	home := home(t)
	base := filepath.Join(home, ".config/program")
	write(t, base+"/settings.json", `{"theme":"dark","tokenizer":"x"}`)
	for name, text := range map[string]string{
		"id_ed25519": "x", "server.pem": "x", "passwords.txt": "x", ".env": "x", "vault.kdbx": "x", "auth.json": "{}",
		"notes.txt": "-----BEGIN OPENSSH PRIVATE KEY-----\n", "api.ini": "api_key = abcdef123456789", "sync.json": `{"accessToken":"abcdef123456789"}`,
		".ssh/config": "Host x", "Cookies/x": "x", "Cache/duze": "x",
	} {
		write(t, filepath.Join(base, name), text)
	}
	write(t, filepath.Join(home, ".config/google-chrome/Default/Preferences"), "{}")
	write(t, filepath.Join(home, ".ssh/config"), "Host x")
	target := filepath.Join(home, "Blackbox/a.blackbox")
	profile, skipped, err := Save(target, Profile{}, []string{base, filepath.Join(home, ".config/google-chrome"), filepath.Join(home, ".ssh"), "/etc", home}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if names := inside(t, target); names != "folders/0/settings.json blackbox.json" {
		t.Errorf("in pliku jest za dużo: %s", names)
	}
	if len(profile.Folders) != 1 || profile.Folders[0].Files != 1 || len(skipped) < 14 {
		t.Errorf("%+v, pominięte %d", profile.Folders, len(skipped))
	}
	if info, _ := os.Stat(target); info.Mode().Perm() != 0o600 {
		t.Error("plik mogą czytać inni", info.Mode())
	}
}

func work(done *[]string, current map[string]string) Work {
	return Work{
		Installed: func() ([]apps.App, error) { return []apps.App{{ID: "jest", Source: "apt"}}, nil },
		Install: func(list []apps.App, report func(string, apps.Status, string)) error {
			for _, app := range list {
				*done = append(*done, app.ID)
				report(app.String(), apps.Done, "")
			}
			return nil
		},
		Tune: func(changes []tune.Change) error {
			for _, change := range changes {
				current[change.ID] = change.Value
			}
			return nil
		},
		Items: func() []tune.Item {
			return []tune.Item{{ID: "power", Title: "Power supply", Current: current["power"], Options: []tune.Option{{Value: "a", Label: "A"}, {Value: "b", Label: "B"}}}}
		},
		Startup: func() map[string]Autostart { return map[string]Autostart{"Steam": {"id-steam", true}} },
		Switch:  func(id string, on bool) error { *done = append(*done, "startup "+id); return nil },
		Own:     func(name string, _ json.RawMessage) error { *done = append(*done, "own "+name); return nil },
		Trash:   func(path string) error { return os.Rename(path, path+".kosz") },
	}
}

func settle(t *testing.T, runner *Runner) State {
	for range 300 {
		if state := runner.State(); !state.Running {
			return state
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("plan stoi")
	return State{}
}

func TestWholeWayThroughFormat(t *testing.T) {
	home := home(t)
	folder := filepath.Join(home, ".config/program")
	write(t, folder+"/a/b.json", "stare")
	target := filepath.Join(home, "p.blackbox")
	manager := append(apps.Managers(), "apt")[0]
	_, _, err := Save(target, Profile{
		Apps:     []apps.App{{ID: "jest", Source: manager}, {ID: "nowy", Name: "Nowy", Source: manager}, {ID: "obcy", Source: "winget"}, {ID: "--force", Source: manager}},
		Tuning:   []Setting{{ID: "power", Value: "b"}, {ID: "nieznane", Value: "x"}},
		Startup:  []Entry{{"Steam", false}, {"Discord", true}},
		Settings: map[string]json.RawMessage{"settings": json.RawMessage(`{}`), "obce": json.RawMessage(`{}`)},
	}, []string{folder}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	write(t, folder+"/a/b.json", "new")
	var done []string
	current := map[string]string{"power": "a"}
	runner := OpenRunner(home, work(&done, current))
	if err := runner.Load(target); err != nil {
		t.Fatal(err)
	}
	if len(done) != 0 || current["power"] != "a" {
		t.Error("samo wczytanie coś zmieniło")
	}
	steps := runner.State().Steps
	if len(steps) != 8 {
		t.Fatalf("%+v", steps)
	}
	all := []int{}
	for i := range steps {
		all = append(all, i) // także zablokowane, których i tak ma nie ruszyć
	}
	if err := runner.Start(all); err != nil {
		t.Fatal(err)
	}
	state := settle(t, runner)
	if !slices.Equal(done, []string{"nowy", "startup id-steam", "own settings"}) || current["power"] != "b" {
		t.Errorf("%q %v", done, current)
	}
	if content, _ := os.ReadFile(folder + "/a/b.json"); string(content) != "stare" {
		t.Errorf("folder: %s, %+v", content, state.Steps)
	}
	if content, _ := os.ReadFile(folder + ".kosz/a/b.json"); string(content) != "new" {
		t.Error("obecny folder przepadł")
	}
}

func TestPlanSurvivesRestart(t *testing.T) {
	home := home(t)
	var done []string
	state := State{Running: true, Steps: []Step{
		{Kind: KindApp, ID: "apt:pierwszy", On: true, Status: apps.Done},
		{Kind: KindApp, ID: "apt:drugi", On: true, Status: apps.Working},
		{Kind: KindApp, ID: "apt:trzeci", On: true, Status: apps.Waiting},
		{Kind: KindApp, ID: "apt:odznaczony", Status: apps.Waiting},
	}}
	content, _ := json.Marshal(state)
	write(t, filepath.Join(home, stateFile), string(content))
	runner := OpenRunner(home, work(&done, map[string]string{}))
	runner.Resume()
	after := settle(t, runner)
	if !slices.Equal(done, []string{"drugi", "trzeci"}) || !after.Resumed {
		t.Errorf("%q %+v", done, after)
	}
	runner.Resume()
	if len(done) != 2 {
		t.Error("skończony plan ruszył since nowa")
	}
}

func TestEvilProfileStaysInItsFolder(t *testing.T) {
	home := home(t)
	path := filepath.Join(home, "zly.blackbox")
	make := func(folder Folder, names ...string) {
		file, _ := os.Create(path)
		archive := zip.NewWriter(file)
		for _, name := range names {
			writer, _ := archive.Create(name)
			writer.Write([]byte("x"))
		}
		archive.Close()
		file.Close()
	}
	put := func(string) error { return errors.New("nie powinno tu dojść") }
	for _, folder := range []Folder{{Place: "{Config}", Name: "0:../../etc"}, {Place: "{Home}", Name: "0:.ssh"}, {Place: "{Config}", Name: "0:autostart/../../.ssh"}, {Place: "{X}", Name: "0:a"}, {Place: "{Config}", Name: "a"}, {Place: "{Home}", Name: "0:."}} {
		make(folder, "folders/0/a")
		if unpack(path, folder, put) == nil {
			t.Errorf("%+v", folder)
		}
	}
	make(Folder{}, "folders/0/../../../../wyszedl")
	if unpack(path, Folder{Place: "{Config}", Name: "0:program"}, put) == nil {
		t.Error("plik wyszedł poza folder")
	}
	if _, err := os.Stat(filepath.Join(home, "wyszedl")); err == nil {
		t.Error("plik wyszedł poza folder")
	}
}

func TestWholeConfigLeavesBrowsersAndAutostart(t *testing.T) {
	home := home(t)
	for _, name := range []string{"google-chrome/Default/Preferences", "autostart/x.desktop", "discord/settings.json", "fish/config.fish"} {
		write(t, filepath.Join(home, ".config", name), "x")
	}
	target := filepath.Join(home, "p.blackbox")
	if _, _, err := Save(target, Profile{}, []string{filepath.Join(home, ".config")}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if names := inside(t, target); names != "folders/0/fish/config.fish blackbox.json" {
		t.Error(names)
	}
	if _, err := locate(filepath.Join(home, ".config/autostart")); err == nil {
		t.Error("autostart da się odtworzyć of pliku")
	}
}

func TestSetsFitTheSystem(t *testing.T) {
	for _, set := range Sets([]string{"winget"}) {
		for _, one := range set.Apps {
			if one.App.Source != "winget" || !apps.Proper(one.App.ID) {
				t.Errorf("%+v", one)
			}
		}
	}
	if len(Sets(nil)) != 0 {
		t.Error("bez menedżera pakietów nie ma czego proponować")
	}
}
