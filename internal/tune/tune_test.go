package tune

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// pretend podstawia ustawienia, które żyją tylko w pamięci.
func pretend(t *testing.T, admin bool) map[string]string {
	state := map[string]string{"a": "on", "b": "raw:7"}
	usual := catalog
	catalog = func() []tweak {
		one := func(id string, admin bool) tweak {
			return tweak{Item: Item{ID: id, Title: "Ustawienie " + id, Options: onOff("Włączone", "Wyłączone"), Admin: admin}, exact: id == "b",
				read: func() (string, error) {
					if state[id] == "" {
						return "", errors.New("brak")
					}
					return state[id], nil
				},
				write: func(value string) error { state[id] = value; return nil }}
		}
		return []tweak{one("a", false), one("b", admin), one("c", false)}
	}
	t.Cleanup(func() { catalog = usual })
	return state
}

func open(t *testing.T, directory string, elevate func(...string) error) *Manager {
	manager, err := Open(directory, elevate)
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func TestMissingSettingsAreNotShown(t *testing.T) {
	pretend(t, false)
	if items := Items(); len(items) != 2 || items[0].Current != "on" {
		t.Errorf("%+v", items)
	}
}

func TestUndoRestoresExactValueAfterRestart(t *testing.T) {
	state := pretend(t, false)
	directory := t.TempDir()
	manager := open(t, directory, nil)
	if err := manager.Apply([]Change{{"a", "off"}, {"b", "on"}}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Apply([]Change{{"b", "off"}}); err != nil {
		t.Fatal(err)
	}
	manager = open(t, directory, nil)
	history := manager.History()
	if len(history) != 3 || history[0].Item != "b" || history[1].Labels != [2]string{"inna wartość", "Włączone"} {
		t.Fatalf("%+v", history)
	}
	// Obie zmiany `b` naraz: ma wrócić wartość sprzed pierwszej z nich.
	if err := manager.Undo([]string{history[0].ID, history[1].ID}); err != nil {
		t.Fatal(err)
	}
	if state["b"] != "raw:7" || state["a"] != "off" {
		t.Errorf("%v", state)
	}
	history = manager.History()
	if len(history) != 3 || history[0].Undone.IsZero() || history[1].Undone.IsZero() || !history[2].Undone.IsZero() {
		t.Errorf("%+v", history)
	}
	if manager.Undo([]string{history[0].ID}) == nil {
		t.Error("tej samej zmiany nie da się cofnąć dwa razy")
	}
}

func TestNothingOutsideTheListGetsWritten(t *testing.T) {
	state := pretend(t, false)
	for _, change := range []Change{{"a", "raw:5"}, {"a", "maybe"}, {"other", "on"}} {
		if err := Write([]Change{{"a", "off"}, change}, false); err == nil || state["a"] != "on" {
			t.Errorf("%v: %v", change, state)
		}
	}
}

func TestAdminChangesGoThroughElevation(t *testing.T) {
	state := pretend(t, true)
	manager := open(t, t.TempDir(), func(arguments ...string) error {
		if arguments[0] != Command || len(arguments) != 2 {
			t.Errorf("%q", arguments)
		}
		change, err := Parse(arguments[1])
		if err != nil {
			return err
		}
		return Write([]Change{change}, true)
	})
	if err := manager.Apply([]Change{{"a", "off"}, {"b", "on"}}); err != nil {
		t.Fatal(err)
	}
	if state["a"] != "off" || state["b"] != "on" || len(manager.History()) != 2 {
		t.Errorf("%v %+v", state, manager.History())
	}
	refused := errors.New("bez zgody")
	manager.Elevate = func(...string) error { return refused }
	if err := manager.Apply([]Change{{"b", "off"}}); !errors.Is(err, refused) || len(manager.History()) != 2 {
		t.Errorf("odmowa nie jest zmianą: %v", err)
	}
	if err := manager.Undo([]string{manager.History()[0].ID}); !errors.Is(err, refused) || !manager.History()[0].Undone.IsZero() {
		t.Errorf("odmowa przy cofaniu zostawia zmianę do cofnięcia: %v", err)
	}
}

func find(findings []Finding, id string) *Finding {
	for i := range findings {
		if strings.HasPrefix(findings[i].ID, id) {
			return &findings[i]
		}
	}
	return nil
}

func TestCheckPutsStabilityFirst(t *testing.T) {
	on := true
	findings := Facts{
		Hardware: 1, Free: 0.09, Uptime: 9 * 24 * time.Hour, MemoryIntegrity: &on, PlanSaver: true,
		Displays: []Display{{"1", 2560, 1440, 60, 165}, {"2", 1920, 1080, 60, 60}},
		Sticks:   []Stick{{Slot: "A2", Size: 16384, Speed: 2133}}, Slots: 4,
	}.Check()
	if findings[0].ID != "stability" || findings[0].Tone != First {
		t.Errorf("%+v", findings[0])
	}
	for id, tone := range map[string]Tone{"space": Advice, "refresh:1": Advice, "ram": Advice, "uptime": Info, "plan": Advice, "integrity": Info} {
		if found := find(findings, id); found == nil || found.Tone != tone {
			t.Errorf("%s: %+v", id, found)
		}
	}
	if find(findings, "refresh:2") != nil || find(findings, "restart") != nil {
		t.Error("rada bez powodu")
	}
}

func TestHealthyComputerGetsNoAdvice(t *testing.T) {
	findings := Facts{Free: 0.5, Displays: []Display{{"1", 2560, 1440, 144, 144}}, Sticks: []Stick{{Slot: "A2", Size: 16384, Speed: 3600}, {Slot: "B2", Size: 16384, Speed: 3600}}, Slots: 4, KnownStartup: true, UsualMemory: 400}.Check()
	for _, finding := range findings {
		if finding.Tone != Good {
			t.Errorf("%+v", finding)
		}
	}
	if len(findings) != 4 {
		t.Errorf("%+v", findings)
	}
}

func TestUnknownFactsStaySilent(t *testing.T) {
	if findings := (Facts{}).Check(); len(findings) != 0 {
		t.Errorf("%+v", findings)
	}
}

func TestSticksFromFirmware(t *testing.T) {
	stick := make([]byte, 0x22)
	stick[0], stick[1] = 17, 0x22
	stick[0x0c], stick[0x0d] = 0x00, 0x40 // 16384 MB
	stick[0x10] = 1
	stick[0x15], stick[0x16] = 0x10, 0x0e // 3600
	stick[0x20], stick[0x21] = 0x55, 0x08 // naprawdę 2133
	empty := make([]byte, 0x22)
	empty[0], empty[1] = 17, 0x22
	table := append([]byte{0, 4, 0, 0, 0, 0}, stick...) // najpierw struktura bez tekstów
	table = append(table, "DIMM A2\x00Bank\x00\x00"...)
	table = append(append(table, empty...), 0, 0)
	sticks, slots := parseSticks(table)
	if slots != 2 || len(sticks) != 1 || sticks[0].Slot != "DIMM A2" || sticks[0].Size != 16384 || sticks[0].Speed != 2133 {
		t.Errorf("%d %+v", slots, sticks)
	}
	for i := range table {
		parseSticks(table[:i]) // urwana tabela nie może wywrócić programu
	}
}

func TestFreshSystem(t *testing.T) {
	sticks := func(speed, rated, basic int) []Stick {
		return []Stick{{Size: 8192, Speed: speed, Rated: rated, Basic: basic}, {Size: 8192, Speed: speed, Rated: rated, Basic: basic}}
	}
	find := func(facts Facts, id string) Finding {
		for _, finding := range facts.Check() {
			if finding.ID == id {
				return finding
			}
		}
		return Finding{}
	}
	for _, one := range []struct {
		speed, rated, basic int
		tone                Tone
	}{{2133, 3200, 2666, Advice}, {2133, 2133, 2666, Info}, {3200, 3200, 2666, Good}, {1600, 1600, 0, Good}} {
		if got := find(Facts{Sticks: sticks(one.speed, one.rated, one.basic)}, "ram"); got.Tone != one.tone {
			t.Errorf("%+v: %+v", one, got)
		}
	}
	facts := Facts{Broken: []Device{{Name: "Ethernet Controller", NoDriver: true, Code: 28}, {Name: "Kamera", Code: 10}}, Updated: time.Now().Add(-60 * 24 * time.Hour)}
	if got := find(facts, "nodriver"); !strings.Contains(got.Title, "Ethernet") || strings.Contains(got.Title, "Kamera") {
		t.Error(got)
	}
	if got := find(facts, "broken"); !strings.Contains(got.Title, "Kamera (kod 10)") {
		t.Error(got)
	}
	if find(facts, "updates").Tone != Advice || find(Facts{}, "updates").ID != "" {
		t.Error("aktualizacje: bez danych nie wolno nic mówić")
	}
}
