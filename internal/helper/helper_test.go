package helper

import (
	"errors"
	"testing"
	"time"
)

func settle(t *testing.T, manager *Manager) State {
	t.Helper()
	for range 200 {
		if state := manager.State(); state.Step == "" {
			return state
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("czynność się nie skończyła")
	return State{}
}

func TestDeclinedConsentIsNotAnError(t *testing.T) {
	declined := errors.New("odmowa")
	var asked []string
	manager := &Manager{Declined: declined, Elevate: func(arguments ...string) error {
		asked = append(asked, arguments...)
		return declined
	}}
	if err := manager.Remove(); err != nil {
		t.Fatal(err)
	}
	if state := settle(t, manager); state.Failure != "nothing changed without your approval in the Windows prompt" {
		t.Error(state.Failure)
	}
	if len(asked) != 1 || asked[0] != CommandRemove {
		t.Error(asked)
	}
}

func TestOneActionAtATime(t *testing.T) {
	wait := make(chan struct{})
	manager := &Manager{Elevate: func(...string) error { <-wait; return errors.New("koniec") }}
	if err := manager.Retry(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Remove(); !errors.Is(err, errBusy) {
		t.Error(err)
	}
	close(wait)
	settle(t, manager)
}
