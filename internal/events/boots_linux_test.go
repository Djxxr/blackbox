package events

import (
	"testing"
	"time"
)

func lines(messages ...string) []journalLine {
	var list []journalLine
	for _, message := range messages {
		list = append(list, journalLine{"MESSAGE": message})
	}
	return list
}

func TestEndings(t *testing.T) {
	stopped := append(lines("Stopped target Basic System."), journalLine{"MESSAGE": "Journal stopped", "MESSAGE_ID": journalStopped})
	for name, one := range map[string]struct {
		tail []journalLine
		want ending
	}{
		"shut down":      {stopped, ending{known: true, clean: true, last: "Journal stopped"}},
		"target":         {lines("Reached target System Power Off.", "Shutting down."), ending{known: true, clean: true, last: "Shutting down."}},
		"SIGTERM":        {lines("Received SIGTERM from PID 1 (systemd-shutdow)."), ending{known: true, clean: true, last: "Received SIGTERM from PID 1 (systemd-shutdow)."}},
		"cut":            {lines("Started Firefox.", "usb 1-2: new high-speed device"), ending{known: true, last: "usb 1-2: new high-speed device"}},
		"asleep":         {lines("PM: suspend entry (s2idle)"), ending{known: true, asleep: true, last: "PM: suspend entry (s2idle)"}},
		"woke up, crash": {lines("PM: suspend entry (deep)", "PM: suspend exit", "ok"), ending{known: true, last: "ok"}},
		"no access":      {nil, ending{}},
	} {
		if got := endingOf(one.tail); got != one.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestSuddenPowerOffAppearsAfterTheNextStart(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	at := func(hours int) int64 { return now.Add(time.Duration(hours) * time.Hour).UnixMicro() }
	list := []boot{{"clean", at(-40), at(-30)}, {"cut", at(-20), at(-12)}, {"hidden", at(-10), at(-6)}, {"now", at(-5), at(0)}}
	found := between(list, now.Add(-48*time.Hour), func(id string) ending {
		return map[string]ending{"clean": {known: true, clean: true}, "cut": {known: true, last: "x"}, "now": {known: true}}[id]
	})
	var off []Event
	for _, event := range found {
		if event.Type == PowerLoss {
			off = append(off, event)
		}
	}
	if len(found) != 5 || len(off) != 1 || off[0].Time.Before(time.UnixMicro(at(-10))) || off[0].Field("Last entry") != "x" {
		t.Fatalf("%+v", found)
	}
}

func TestStuckProgram(t *testing.T) {
	found := parseKernel([]byte(`{"MESSAGE":"INFO: task rsync:4121 blocked for more than 122 seconds.","__REALTIME_TIMESTAMP":"1766000000000000"}`))
	if len(found) != 1 || found[0].Type != AppHang || found[0].Program != "rsync" {
		t.Fatalf("%+v", found)
	}
}
