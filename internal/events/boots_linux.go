package events

import (
	"encoding/json"
	"regexp"
	"sync"
	"time"

	"blackbox/internal/run"
)

// A shutdown leaves a trace at the very end of the journal. When a boot has none, the computer went out without shutting down.

const (
	shuttingDown   = "98268866d1d54a499c4e98921d93bc40" // logind: the system is going down
	journalStopped = "d93fb3c9c24d451a97cea615ce59c00b"
	tailLines      = "60"
	afterStart     = time.Second
)

var (
	goingDown = regexp.MustCompile(`(?i)reached target .*(power.?off|reboot|shutdown|halt|kexec)|^(powering off|rebooting|shutting down|halting)|system is (powering down|rebooting|halted)|received SIGTERM from PID 1 `)
	toSleep   = regexp.MustCompile(`PM: suspend entry|PM: hibernation: hibernation entry|Entering sleep state|Performing sleep operation|Suspending system`)
	wakingUp  = regexp.MustCompile(`PM: suspend exit|PM: hibernation: hibernation exit|System returned from sleep`)
)

type boot struct {
	ID    string `json:"boot_id"`
	First int64  `json:"first_entry"`
	Last  int64  `json:"last_entry"`
}

// ending says how a boot ended. The past doesn't change, so each one is read once.
type ending struct {
	known, clean, asleep bool
	last                 string
}

var endings struct {
	sync.Mutex
	boots map[string]ending
}

func boots(from time.Time) []Event {
	output, err := run.Output("journalctl", "--list-boots", "-o", "json", "--no-pager")
	if err != nil {
		return nil
	}
	var list []boot
	json.Unmarshal(output, &list)
	return between(list, from, func(id string) ending {
		endings.Lock()
		defer endings.Unlock()
		if known, ok := endings.boots[id]; ok {
			return known
		}
		// A standard account outside the systemd-journal group sees only its own entries, and those always break off suddenly.
		system, err := run.Output("journalctl", "-o", "json", "--no-pager", "-b", id, "-n", "1", "_PID=1")
		result := ending{}
		if err == nil && len(journal(system)) > 0 {
			if tail, err := run.Output("journalctl", "-o", "json", "--no-pager", "-b", id, "-n", tailLines); err == nil {
				result = endingOf(journal(tail))
			}
		}
		if endings.boots == nil {
			endings.boots = map[string]ending{}
		}
		endings.boots[id] = result
		return result
	})
}

// between turns boots into events. Like Windows, it puts a sudden power-off right after the next start, because only then is it known.
func between(list []boot, from time.Time, end func(id string) ending) []Event {
	var found []Event
	for i, one := range list {
		started := time.UnixMicro(one.First)
		found = append(found, Event{Time: started, Kind: Boot, Type: Started, Title: "Computer turned on", Source: "journald"})
		if i == 0 || started.Before(from) || list[i-1].ID == "" {
			continue
		}
		if before := end(list[i-1].ID); before.known && !before.clean {
			event := Event{Time: started.Add(afterStart), Kind: Power, Type: PowerLoss, Title: "Sudden power-off", Source: "journald"}
			event.Raw = append(event.Raw, Field{"Last entry", before.last}, Field{"Last entry at", time.UnixMicro(list[i-1].Last).Local().Format("2006-01-02 15:04:05")})
			if before.asleep {
				event.Raw = append(event.Raw, Field{"SleepInProgress", "true"})
			}
			found = append(found, event)
		}
	}
	return found
}

func endingOf(tail []journalLine) ending {
	if len(tail) == 0 {
		return ending{}
	}
	result := ending{known: true, last: tail[len(tail)-1].text("MESSAGE")}
	for _, line := range tail {
		id, message := line.text("MESSAGE_ID"), line.text("MESSAGE")
		if id == shuttingDown || id == journalStopped || line.text("SYSLOG_IDENTIFIER") == "systemd-shutdown" || goingDown.MatchString(message) {
			result.clean = true
		}
		if toSleep.MatchString(message) {
			result.asleep = true
		} else if wakingUp.MatchString(message) {
			result.asleep = false
		}
	}
	return result
}
