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
		c.driver("ndis.sys", at.Add(100*time.Millisecond), 2*time.Millisecond) // obok, ale za krótko
	}
	report := c.report(start.Add(time.Minute))
	verdict := report.Verdict
	if verdict.Title != "Przy zacięciach komputer czekał na dysk WDC" || !strings.Contains(verdict.Guess, "3 z 3") || !strings.Contains(verdict.Guess, "nie dowód") {
		t.Errorf("%+v", verdict)
	}
	for _, stall := range report.Stalls {
		if len(stall.With) != 1 {
			t.Errorf("%q", stall.With)
		}
	}

	quiet := newCollector(start)
	quiet.driver("nvlddmkm.sys", start, 50*time.Microsecond)
	if verdict := quiet.report(start.Add(time.Minute)).Verdict; !strings.Contains(verdict.Title, "nic nie blokowało") || !strings.Contains(verdict.Facts[0], "ani razu") {
		t.Errorf("%+v", verdict)
	}
	alone := newCollector(start)
	alone.stall(start, start.Add(time.Second))
	if verdict := alone.report(start.Add(time.Minute)).Verdict; !strings.Contains(verdict.Title, "nic z mierzonych") {
		t.Errorf("%+v", verdict)
	}
}
