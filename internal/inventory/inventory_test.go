package inventory

import (
	"reflect"
	"testing"
)

func item(category Category, key, value string) Item {
	return Item{Category: category, Key: key, Name: key, Value: value}
}

func TestDiffFindsEveryKindOfChange(t *testing.T) {
	before := Snapshot{Items: []Item{item(Programs, "steam", "1"), item(Programs, "game", "1"), item(Ports, "80", "nginx")}}
	after := Snapshot{Items: []Item{item(Programs, "steam", "2"), item(Autostart, "syf", "x.exe"), item(Ports, "80", "nginx")}}
	want := []Change{
		{Category: Programs, Name: "game", Kind: "removed", Before: "1"},
		{Category: Programs, Name: "steam", Kind: "changed", Before: "1", After: "2"},
		{Category: Autostart, Name: "syf", Kind: "added", After: "x.exe"},
	}
	if got := Diff(before, after); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if same := Diff(after, after); len(same) != 0 {
		t.Fatalf("%+v", same)
	}
}

func TestFailedCategoryIsNotReportedAsRemoved(t *testing.T) {
	before := Snapshot{Items: []Item{item(Tasks, "copy", "x")}}
	if got := Diff(before, Snapshot{Failed: []Category{Tasks}}); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestRestartedProgramWithRandomPortIsNoChange(t *testing.T) {
	if a, b := portItem("TCP", 49703, "gra.exe", true), portItem("TCP", 51234, "gra.exe", true); a != b {
		t.Fatal(a, b)
	}
	if a, b := portItem("TCP", 3000, "gra.exe", true), portItem("TCP", 3000, "gra.exe", false); a == b {
		t.Fatal("opening a port to the network has to be visible")
	}
}

func TestRealSystemIsStable(t *testing.T) {
	first, second := Take(), Take()
	counts := map[Category]int{}
	for _, item := range first.Items {
		counts[item.Category]++
		if item.Name == "" {
			t.Errorf("an entry without a name: %+v", item)
		}
	}
	t.Log(counts, "not read:", first.Failed)
	if changes := Diff(first, second); len(changes) != 0 {
		t.Fatalf("two snapshots in a row differ: %+v", changes)
	}
}

func TestOldPolishSnapshotDoesNotLookLikeAChange(t *testing.T) {
	var old, now Snapshot
	for _, pair := range [][2]Item{
		{{Category: "uslugi", Key: "usluga:Spooler", Value: `automatycznie, C:\Windows\spoolsv.exe`}, {Category: Services, Key: "service:Spooler", Value: `automatically, C:\Windows\spoolsv.exe`}},
		{{Category: "uslugi", Key: "usluga:X", Value: "na żądanie"}, {Category: Services, Key: "service:X", Value: "on demand"}},
		{{Category: "uslugi", Key: "usluga:Y", Value: `wyłączona, C:\y.exe`}, {Category: Services, Key: "service:Y", Value: `turned off, C:\y.exe`}},
		{{Category: "uslugi", Key: "systemowa:a.service", Value: "/a"}, {Category: Services, Key: "system:a.service", Value: "/a"}},
		{{Category: "uslugi", Key: "użytkownika:a.service", Value: "/a"}, {Category: Services, Key: "user's:a.service", Value: "/a"}},
		{{Category: "programy", Key: "komputer:7-Zip", Value: "24.09"}, {Category: Programs, Key: "computer:7-Zip", Value: "24.09"}},
		{{Category: "programy", Key: "komputer, 32 bity:Mój komputer", Value: "1"}, {Category: Programs, Key: "computer, 32-bit:Mój komputer", Value: "1"}},
		{{Category: "programy", Key: "sklep:Spotify:x64", Value: "1"}, {Category: Programs, Key: "store:Spotify:x64", Value: "1"}},
		{{Category: Autostart, Key: "użytkownikOnce:Steam", Value: `wyłączony: C:\steam.exe`}, {Category: Autostart, Key: "userOnce:Steam", Value: `turned off: C:\steam.exe`}},
		{{Category: Autostart, Key: `C:\Startup\a.lnk`, Value: "włączony"}, {Category: Autostart, Key: `C:\Startup\a.lnk`, Value: "on"}},
		{{Category: "zadania", Key: `\A`, Value: "wyłączone: wbudowana czynność Windowsa"}, {Category: Tasks, Key: `\A`, Value: "turned off: built-in Windows action"}},
		{{Category: "sterowniki", Key: "urzadzenie:Display:RTX", Value: "1"}, {Category: Drivers, Key: "device:Display:RTX", Value: "1"}},
		{{Category: "porty", Key: "TCP:tymczasowy:steam.exe:true", Value: "steam.exe"}, {Category: Ports, Key: "TCP:temporary:steam.exe:true", Value: "steam.exe"}},
		{{Category: "ustawienia", Key: `path:użytkownik:c:\komputer`}, {Category: Settings, Key: `path:user:c:\komputer`}},
		{{Category: "ustawienia", Key: "/etc/fstab", Value: "treść d4df081b"}, {Category: Settings, Key: "/etc/fstab", Value: "content d4df081b"}},
		{{Category: System, Key: "windows", Value: "25H2, kompilacja 26200.1"}, {Category: System, Key: "windows", Value: "25H2, build 26200.1"}},
		{{Category: System, Key: "KB1", Value: "zainstalowana"}, {Category: System, Key: "KB1", Value: "installed"}},
	} {
		old.Items, now.Items = append(old.Items, pair[0]), append(now.Items, pair[1])
	}
	old.Failed = []Category{"sprzet"}
	old.Modern()
	if got := Diff(old, now); len(got) != 0 || old.Failed[0] != Hardware {
		t.Fatalf("%+v", got)
	}
}
