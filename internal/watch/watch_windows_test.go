package watch

import (
	"os"
	"testing"
	"time"
)

func TestServiceListens(t *testing.T) {
	if os.Getenv("BLACKBOX_TEST_WATCH") == "" {
		t.Skip("install the service first and set BLACKBOX_TEST_WATCH=1")
	}
	m := &Manager{Version: os.Getenv("BLACKBOX_TEST_VERSION")}
	for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		if state := m.State(); state.Running && !state.Outdated && state.Problem == "" {
			time.Sleep(5 * time.Second)
			if state = m.State(); state.Running && state.Problem == "" {
				t.Logf("%+v", state)
				return
			}
		}
	}
	t.Fatalf("%+v, failure %q", m.State(), definition.Remembered(failureValue))
}
