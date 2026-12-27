package watch

import (
	"testing"
	"time"
)

func TestTurningOnAndOff(t *testing.T) {
	m := &Manager{Version: "1", Directory: t.TempDir()}
	if m.State().On {
		t.Fatal("it is on without asking")
	}
	m.Follow(true)
	m.Follow(true)
	time.Sleep(100 * time.Millisecond)
	if state := m.State(); !state.On || state.Admin {
		t.Errorf("%+v", state)
	}
	m.Follow(false)
	if m.State().On {
		t.Error("it is still on")
	}
	m.Follow(false)
}
