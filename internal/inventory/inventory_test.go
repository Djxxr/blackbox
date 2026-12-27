package inventory

import (
	"reflect"
	"testing"
)

func item(category Category, key, value string) Item {
	return Item{Category: category, Key: key, Name: key, Value: value}
}

func TestDiffFindsEveryKindOfChange(t *testing.T) {
	before := Snapshot{Items: []Item{item(Programs, "steam", "1"), item(Programs, "gra", "1"), item(Ports, "80", "nginx")}}
	after := Snapshot{Items: []Item{item(Programs, "steam", "2"), item(Autostart, "syf", "x.exe"), item(Ports, "80", "nginx")}}
	want := []Change{
		{Category: Programs, Name: "gra", Kind: "removed", Before: "1"},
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
	before := Snapshot{Items: []Item{item(Tasks, "kopia", "x")}}
	if got := Diff(before, Snapshot{Failed: []Category{Tasks}}); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestRestartedProgramWithRandomPortIsNoChange(t *testing.T) {
	if a, b := portItem("TCP", 49703, "gra.exe", true), portItem("TCP", 51234, "gra.exe", true); a != b {
		t.Fatal(a, b)
	}
	if a, b := portItem("TCP", 3000, "gra.exe", true), portItem("TCP", 3000, "gra.exe", false); a == b {
		t.Fatal("otwarcie portu na sieć musi być widoczne")
	}
}

func TestRealSystemIsStable(t *testing.T) {
	first, second := Take(), Take()
	counts := map[Category]int{}
	for _, item := range first.Items {
		counts[item.Category]++
		if item.Name == "" {
			t.Errorf("wpis bez nazwy: %+v", item)
		}
	}
	t.Log(counts, "nieodczytane:", first.Failed)
	if changes := Diff(first, second); len(changes) != 0 {
		t.Fatalf("dwa spisy pod rząd różnią się: %+v", changes)
	}
}
