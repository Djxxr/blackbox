package trace

import (
	"strings"
	"testing"
	"time"
)

func TestVerdictKeepsFactsAndGuessesApart(t *testing.T) {
	start := time.Now()
	c := newCollector(start)
	for i := range 3 {
		at := start.Add(time.Duration(i+1) * 10 * time.Second)
		c.stall(at, at.Add(400*time.Millisecond))
		c.disk("WDC", "steam.exe", at.Add(390*time.Millisecond), 380*time.Millisecond)
		c.driver("ndis.sys", at.Add(100*time.Millisecond), 2*time.Millisecond) // next to it, but too short
	}
	report := c.report(start.Add(time.Minute))
	verdict := report.Verdict
	if verdict.Title != "During the hitches the computer was waiting for disk WDC" || !strings.Contains(verdict.Guess, "3 of 3") || !strings.Contains(verdict.Guess, "not proof") {
		t.Errorf("%+v", verdict)
	}
	for _, stall := range report.Stalls {
		if len(stall.With) != 1 {
			t.Errorf("%q", stall.With)
		}
	}

	quiet := newCollector(start)
	quiet.driver("nvlddmkm.sys", start, 50*time.Microsecond)
	if verdict := quiet.report(start.Add(time.Minute)).Verdict; !strings.Contains(verdict.Title, "Nothing blocked") || !strings.Contains(verdict.Facts[0], "never") {
		t.Errorf("%+v", verdict)
	}
	alone := newCollector(start)
	alone.stall(start, start.Add(time.Second))
	if verdict := alone.report(start.Add(time.Minute)).Verdict; !strings.Contains(verdict.Title, "nothing that was measured") {
		t.Errorf("%+v", verdict)
	}
}
