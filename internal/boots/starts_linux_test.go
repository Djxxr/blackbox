package boots

import (
	"testing"
	"time"
)

func TestRealStart(t *testing.T) {
	starts, err := Starts(time.Now().AddDate(-10, 0, 0))
	if err != nil || len(starts) != 1 || starts[0].At <= 0 || starts[0].At > time.Now().UnixMilli() {
		t.Fatal(starts, err)
	}
	run, ok := Now(starts[0])
	t.Log(starts[0], run, ok)
}
