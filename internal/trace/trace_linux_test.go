package trace

import (
	"testing"
	"time"
)

func TestPressureAndStat(t *testing.T) {
	text := "some avg10=0.00 avg60=0.00 avg300=0.00 total=5000\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=1500\n"
	if got := pressure(text); got != 1500*time.Microsecond {
		t.Error(got)
	}
	if got := pressure("some avg10=0 total=7\nfull avg10=0 total=0\n"); got != 7*time.Microsecond {
		t.Error(got)
	}
	if name, state := parseStat("12 (dziwna (nazwa)) D 1 2 3"); name != "dziwna (nazwa)" || state != "D" {
		t.Error(name, state)
	}
	if name, _ := parseStat("śmieci"); name != "" {
		t.Error(name)
	}
}

func TestShortRun(t *testing.T) {
	last := 0
	report, err := Run(400*time.Millisecond, nil, func(percent int) { last = percent })
	if err != nil || report.Seconds < 0.3 || last < 90 || report.Verdict.Title == "" {
		t.Errorf("%+v %v %d", report, err, last)
	}
}
