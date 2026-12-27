package diagnose

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"blackbox/internal/events"
	"blackbox/internal/trace"
)

// frozen turns freezes caught in the act into issues, one for each driver or disk that was working during them.
func frozen(caught []trace.Caught, evidence Evidence) []Issue {
	groups := map[string][]trace.Caught{}
	for _, one := range caught {
		name, _, _ := one.Blames()
		name, _, _ = strings.Cut(name, " (waiting: ")
		groups[strings.ToLower(name)] = append(groups[strings.ToLower(name)], one)
	}
	var issues []Issue
	for key, found := range groups {
		issue := explainFrozen(found)
		issue.ID = "caught:" + key
		issue.Onset = onset(ascending(issue.Times), evidence.Recorded, evidence.Changes, issue.Part, "", evidence.Now)
		issues = append(issues, issue)
	}
	return issues
}

func explainFrozen(found []trace.Caught) Issue {
	last := found[len(found)-1]
	name, what, step := last.Blames()
	waiting := ""
	if disk, program, ok := strings.Cut(name, " (waiting: "); ok {
		name, waiting = disk, strings.TrimSuffix(program, ")")
	}
	driver := len(last.With) > 0 && strings.HasPrefix(last.With[0], "driver ")
	issue := Issue{
		Area: Freezes, Part: System, Weight: Notable, Count: len(found), Until: last.At.UnixMilli() + int64(last.Took),
		Title:   "Freeze caught in the act",
		Meaning: "The whole computer stood still for a moment. Blackbox was listening then, so it knows what was working at that time.",
		Unknown: "What was working during a freeze isn't always what caused it. The more freezes with the same name, the stronger the lead.",
	}
	if last.Kind == trace.Wait {
		issue.Part, issue.Meaning = Disk, "The disk took far too long to answer. Programs that needed it stood still, and the rest worked."
	}
	if name != "" {
		issue.Title += ": " + name
	}
	if strings.Contains(what, "graphics") {
		issue.Part = GPU
	}
	worst := 0.0
	for _, one := range found {
		issue.Times = append(issue.Times, one.At.UnixMilli())
		worst = max(worst, one.Took)
	}
	slices.Reverse(issue.Times)
	issue.Times = issue.Times[:min(len(issue.Times), mostTimes)]
	issue.Facts = []string{fmt.Sprintf("Blackbox caught this %s, most recently %s. The longest lasted %s.", times(len(found)), moment(last.At), length(int64(worst)))}
	switch {
	case driver && what != "":
		issue.Facts = append(issue.Facts, fmt.Sprintf("Each time, the driver %s was occupying the processor. It is %s.", name, what))
	case driver:
		issue.Facts = append(issue.Facts, fmt.Sprintf("Each time, the driver %s was occupying the processor.", name))
	case waiting != "":
		issue.Facts = append(issue.Facts, "Last time, this program was waiting for the disk: "+waiting+".")
	case name == "":
		issue.Facts = append(issue.Facts, "No driver and no disk took a noticeable part of that time.")
	}
	strength := Possible
	if len(found) >= 3 {
		strength = Strong
	}
	switch {
	case driver:
		issue.Causes = []Cause{{"The driver " + name, strength, "While a driver occupies the processor like this, nothing else gets a turn."}}
	case last.Kind == trace.Wait:
		issue.Causes = []Cause{{"The disk or its connection", strength, "A healthy disk answers in a fraction of this time."}, {"A very heavy load on the disk", Weak, "A download, a scan or an update can keep an HDD busy like this."}}
	case name != "":
		issue.Causes = []Cause{{"Waiting for a slow disk", strength, "The computer stood still exactly when it was waiting for it."}}
	default:
		issue.Causes = []Cause{{"The hardware or the BIOS itself", Weak, "It can stop the processor in a way the system doesn't see."}}
	}
	if step != "" {
		issue.Steps = append(issue.Steps, step)
	}
	issue.Steps = append(issue.Steps, "Look at this moment on the Timeline: you can see what was running and what changed before it.")
	for _, one := range slices.Backward(found) {
		if len(issue.Records) == mostRecord {
			break
		}
		issue.Records = append(issue.Records, Record{one.At, "Blackbox measurement", []events.Field{
			{Name: "Duration", Value: length(int64(one.Took))}, {Name: "Working then", Value: strings.Join(one.With, "; ")},
		}})
	}
	return issue.complete()
}

// covers says whether something was caught in the act during the given time, so that the same freeze isn't listed twice.
func covers(caught []trace.Caught, from, to int64) bool {
	const around = int64(5 * time.Second / time.Millisecond)
	return slices.ContainsFunc(caught, func(one trace.Caught) bool {
		at := one.At.UnixMilli()
		return at >= from-around && at <= to+around
	})
}
