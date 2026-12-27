package trace

import (
	"testing"
	"time"
)

func TestWatcherWritesDownOnlyRealStalls(t *testing.T) {
	var caught []Caught
	w := &watcher{keep: func(one Caught) { caught = append(caught, one) }}
	start := time.Now()
	at := func(ms int) time.Time { return start.Add(time.Duration(ms) * time.Millisecond) }
	w.driver("short.sys", at(100), 200*time.Microsecond)
	w.driver("nvlddmkm.sys", at(1400), 380*time.Millisecond)
	w.driver("ndis.sys", at(1200), 2*time.Millisecond)
	w.tick(at(1500))
	if len(caught) != 0 || len(w.recent) != 2 {
		t.Fatal(caught, w.recent)
	}
	w.stall(Caught{At: at(1000), Took: 420, Kind: Freeze})
	w.disk("WDC", "steam.exe", at(3200), 1700*time.Millisecond)
	w.tick(at(3300)) // too early, the rest may still be on its way
	if len(caught) != 0 {
		t.Fatal(caught)
	}
	w.tick(at(6000))
	if len(caught) != 1 || caught[0].Kind != Freeze || len(caught[0].With) != 1 || caught[0].With[0] != "driver nvlddmkm.sys" {
		t.Fatalf("%+v", caught)
	}
	if name, what, step := caught[0].Blames(); name != "nvlddmkm.sys" || what == "" || step == "" || caught[0].Title() != "The computer froze for 0.4 s" {
		t.Error(name, what, step, caught[0].Title())
	}
	w.stall(Caught{At: at(9000), Took: 300, Kind: Freeze}) // the same series
	w.tick(at(20_000))
	if len(caught) != 1 {
		t.Error("a series is one freeze")
	}
	w.disk("WDC", "steam.exe", at(60_000), 2300*time.Millisecond)
	w.tick(at(63_000))
	if len(caught) != 2 || caught[1].Title() != "WDC didn't respond for 2.3 s" {
		t.Fatalf("%+v", caught)
	}
	w.tick(at(200_000))
	if len(w.recent) != 0 {
		t.Error("old actions stayed in memory")
	}
}

func TestWatchStops(t *testing.T) {
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() { done <- Watch(stop, func(Caught) {}) }()
	time.Sleep(300 * time.Millisecond)
	close(stop)
	select {
	case err := <-done:
		t.Log("watching ended:", err)
	case <-time.After(10 * time.Second):
		t.Fatal("it doesn't stop")
	}
}
