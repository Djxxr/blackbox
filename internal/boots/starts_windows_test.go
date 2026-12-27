package boots

import (
	"testing"
	"time"

	"blackbox/internal/deep"
)

// The real log of this computer: every Windows has at least one start in it.
func TestRealStarts(t *testing.T) {
	starts, err := Starts(time.Now().AddDate(-2, 0, 0))
	if err != nil {
		t.Skip("the System log can't be read here: ", err)
	}
	t.Logf("%d starts, the last %+v", len(starts), starts[max(0, len(starts)-3):])
	if len(starts) == 0 {
		t.Error("no starts at all")
	}
	log, err := deep.BootLog()
	t.Logf("boot log: %d, %v", len(log), err)
}
