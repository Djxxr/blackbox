package diagnose

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"blackbox/internal/boots"
)

const muchSlower = 15_000 // milliseconds

// slowerStart turns starts that began to take longer into an issue. What takes more since then is measured, but whether
// it is to blame for the rest stays a lead.
func slowerStart(evidence Evidence) []Issue {
	trend := evidence.Starts
	if trend == nil {
		return nil
	}
	first := time.UnixMilli(trend.Since)
	more := trend.After - trend.Before
	issue := Issue{
		ID: "slower-start", Area: Freezes, Part: System, Weight: Minor, Count: len(trend.Times),
		Title:   "The computer starts slower than before",
		Meaning: "The whole start, counted by the system itself, takes clearly longer than it used to.",
		Unknown: "The numbers are the usual values from several starts, not one bad day. They don't include the time before the system begins to load, that is the BIOS screen.",
	}
	if trend.Metric == boots.After {
		issue.Title = "The computer gets ready slower after signing in"
		issue.Meaning = "After signing in, the computer stays busy clearly longer than it used to, so the first programs open slowly."
		issue.Unknown = "Blackbox measures from signing in until the processor and disks rest for 10 seconds. If you open something heavy right away, that counts too."
	}
	if more >= muchSlower {
		issue.Weight = Notable
	}
	issue.Times = slices.Clone(trend.Times)
	slices.Reverse(issue.Times)
	issue.Times = issue.Times[:min(len(issue.Times), mostTimes)]
	issue.Until = issue.Times[0]
	fact := "A usual start took %s before. Since %s it takes %s."
	if trend.Metric == boots.After {
		fact = "After signing in, the computer usually needed %s before. Since %s it needs %s."
	}
	issue.Facts = append(issue.Facts, fmt.Sprintf(fact, length(trend.Before), date(first), length(trend.After)))
	issue.Facts = append(issue.Facts, fmt.Sprintf("Starts compared: %d before and %d since then.", trend.Counts[0], trend.Counts[1]))
	if trend.Kind == boots.Fast {
		issue.Facts = append(issue.Facts, "Only starts with Fast Startup are compared, because full ones take longer anyway.")
	}
	program := ""
	for _, one := range trend.Grown {
		name := plain(one.Name)
		if program == "" && one.Kind != "device" {
			program = one.Name
		}
		cause := Cause{Text: name, Strength: Possible}
		rise := one.After - one.Before
		switch {
		case one.Kind == "busy" && rise < 1000:
			cause.Why = fmt.Sprintf("Since then it reads and writes %d MB more right after signing in.", one.Disk)
		case one.Kind == "busy" && one.New:
			cause.Why = fmt.Sprintf("It wasn't there before, and now it takes %s of the whole processor right after signing in.", length(one.After))
		case one.Kind == "busy":
			cause.Why = fmt.Sprintf("Right after signing in it now takes %s of the whole processor, and before it took %s.", length(one.After), brief(one.Before))
		case one.New:
			cause.Why = fmt.Sprintf("The system didn't mention it before, and now it says it took %s.", length(one.After))
		default:
			cause.Why = fmt.Sprintf("According to the system it now takes %s, and before it took %s.", length(one.After), brief(one.Before))
		}
		if rise*2 >= more || one.Disk >= 2000 {
			cause.Strength = Strong
		}
		issue.Causes = append(issue.Causes, cause)
		switch one.Kind {
		case "driver", "device":
			issue.Steps = append(issue.Steps, "Check whether there is a newer driver: "+name+".")
		case "service":
			issue.Steps = append(issue.Steps, "Find out which program this service belongs to: "+name+". If you don't need it, uninstall that program.")
		default:
			issue.Steps = append(issue.Steps, "If you don't need this right after turning on, turn it off in Apps, Startup: "+name+".")
		}
	}
	if len(issue.Causes) == 0 {
		issue.Steps = append(issue.Steps, "Look at Apps, Startup, and turn off what you don't need right away.", "Check the health of the disks in Hardware, Disks. A failing disk often shows itself here first.")
	}
	if trend.Metric == boots.After && evidence.Windows {
		issue.Steps = append(issue.Steps, "Run a Deep scan with “Boot log” on. Windows measures its own start in more detail, but only an administrator can read it.")
	}
	issue.Steps = append(issue.Steps, "After a change, wait a few starts. Apps, Startup shows whether they got shorter.")
	times := append([]time.Time{}, ascending(issue.Times)...)
	issue.Onset = since(times, 0, first.Sub(time.UnixMilli(trend.Known)), evidence.Changes, System, strings.TrimSpace(program), evidence.Now)
	return []Issue{issue.complete()}
}

// brief is for a value that may be too small to notice.
func brief(milliseconds int64) string {
	if milliseconds < 1000 {
		return "less than a second"
	}
	return length(milliseconds)
}
