package boost

import (
	"errors"
	"testing"

	"blackbox/internal/meter"
)

type fake struct {
	plan  string
	quiet map[meter.ID]bool
}

func (f *fake) system() System {
	return System{
		Plan: func() string { return f.plan }, SetPlan: func(plan string) error { f.plan = plan; return nil }, Fast: "fast",
		Quiet: func(id meter.ID) (uint32, error) {
			if id.PID == 99 {
				return 0, errors.New("not allowed")
			}
			f.quiet[id] = true
			return 32, nil
		},
		Normal:    func(id meter.ID, _ uint32) error { delete(f.quiet, id); return nil },
		Protected: func(name string) bool { return name == "lsass.exe" },
	}
}

var (
	game    = []meter.ID{{PID: 5, Start: 1}}
	browser = []meter.ID{{PID: 7, Start: 1}, {PID: 99, Start: 1}}
)

func start(t *testing.T, directory string) (*fake, *Boost) {
	system := &fake{"balanced", map[meter.ID]bool{}}
	boost, err := Open(directory, system.system())
	if err != nil {
		t.Fatal(err)
	}
	if boost.Names() != nil {
		t.Fatal("Boost works without asking")
	}
	if err := boost.Set(Config{On: true, Games: []string{"cs2.exe"}, Quiet: []string{"chrome.exe"}, Plan: true}); err != nil {
		t.Fatal(err)
	}
	return system, boost
}

func TestEverythingComesBackAfterTheGame(t *testing.T) {
	system, boost := start(t, t.TempDir())
	boost.Tick(map[string][]meter.ID{"chrome.exe": browser})
	if boost.Active() != nil || system.plan != "balanced" {
		t.Fatal("nothing changes without a game")
	}
	boost.Tick(map[string][]meter.ID{"cs2.exe": game, "chrome.exe": browser})
	if system.plan != "fast" || len(system.quiet) != 1 || system.quiet[game[0]] {
		t.Fatalf("%+v", system)
	}
	later := meter.ID{PID: 8, Start: 2}
	boost.Tick(map[string][]meter.ID{"cs2.exe": game, "chrome.exe": append(browser, later)})
	if !system.quiet[later] {
		t.Error("a new process has to give way too")
	}
	boost.Tick(nil) // one empty sample isn't the end of the game yet
	if boost.Active() == nil {
		t.Error("too early")
	}
	boost.Tick(nil)
	boost.Tick(nil)
	if boost.Active() != nil || system.plan != "balanced" || len(system.quiet) != 0 {
		t.Errorf("%+v", system)
	}
}

func TestCrashDuringGameIsUndoneAtNextStart(t *testing.T) {
	directory := t.TempDir()
	system, boost := start(t, directory)
	boost.Tick(map[string][]meter.ID{"cs2.exe": game, "chrome.exe": browser})
	again, err := Open(directory, system.system())
	if err != nil || again.Active() != nil || system.plan != "balanced" || len(system.quiet) != 0 {
		t.Errorf("%v %+v", err, system)
	}
	if !again.Config().On {
		t.Error("the user's choice stays")
	}
}

func TestPlanChangedByHandStays(t *testing.T) {
	system, boost := start(t, t.TempDir())
	boost.Tick(map[string][]meter.ID{"cs2.exe": game})
	system.plan = "saver"
	boost.Stop()
	if system.plan != "saver" {
		t.Error(system.plan)
	}
}

func TestBadChoicesAreRefused(t *testing.T) {
	_, boost := start(t, t.TempDir())
	for _, config := range []Config{
		{Quiet: []string{"lsass.exe"}}, {Games: []string{`C:\game.exe`}}, {Games: []string{""}}, {Games: []string{"a"}, Quiet: []string{"a"}},
	} {
		if boost.Set(config) == nil {
			t.Errorf("%+v", config)
		}
	}
	if len(boost.Config().Games) != 1 {
		t.Error("a rejected choice doesn't change the previous one")
	}
}
