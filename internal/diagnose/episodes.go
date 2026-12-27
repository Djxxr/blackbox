package diagnose

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"blackbox/internal/events"
	"blackbox/internal/slow"
)

// Krótsze obciążenie to zwykła praca, np. uruchamianie gry, chyba że komputer przestał wtedy nadążać.
const shortestLoad = 60_000

func episodeKey(episode slow.Episode) (string, bool) {
	loaded := episode.Reason == slow.CPU || episode.Reason == slow.Disk
	if loaded && episode.To-episode.From < shortestLoad && episode.Lag < choking {
		return "", false
	}
	return "slow-" + string(episode.Reason) + ":" + strings.ToLower(episode.Culprit), true
}

func explainEpisodes(found []slow.Episode) Issue {
	last := found[len(found)-1]
	name := plain(last.Culprit)
	issue := Issue{Area: Freezes, Part: map[slow.Reason]Part{slow.CPU: CPU, slow.Memory: RAM, slow.Disk: Disk, slow.Lag: System}[last.Reason], Weight: Minor, Until: last.To, Count: len(found)}
	longest, worst := int64(0), int64(0)
	for _, episode := range found {
		issue.Times = append(issue.Times, episode.From)
		longest, worst = max(longest, episode.To-episode.From), max(worst, episode.Lag)
	}
	slices.Reverse(issue.Times)
	issue.Times = issue.Times[:min(len(issue.Times), mostTimes)]

	seen := fmt.Sprintf("Blackbox measured this %s, most recently %s.", times(len(found)), moment(time.UnixMilli(last.From)))
	if longest >= 1000 {
		seen += " The longest lasted " + length(longest) + "."
	}
	issue.Facts = append(issue.Facts, seen)
	used := func(what string) {
		if name != "" {
			issue.Facts = append(issue.Facts, "Last time, the program using the most "+what+" was "+name+": "+amount(last)+".")
		}
	}
	busiest := func(what string) {
		if name != "" {
			issue.Causes = append(issue.Causes, Cause{"Program " + name, Possible, "It was using the most " + what + " then. That doesn't mean it was misbehaving."})
		}
	}
	look := "Look at this moment on the Timeline: you can see what was running and what changed before it."
	switch last.Reason {
	case slow.Lag:
		issue.Weight = Notable
		issue.Title = "System freeze"
		issue.Meaning = "For a moment the computer couldn't keep up. Blackbox measures every few seconds and got no time for it here, so other programs were most likely waiting too."
		used("CPU")
		busiest("CPU")
		issue.Causes = append(issue.Causes, Cause{"A driver or disk the system was waiting for", Weak, "Waiting like this doesn't show up in program usage."})
		issue.Steps = []string{look, "Check the list of issues for a disk or GPU entry from the same time."}
	case slow.Memory:
		issue.Weight = Notable
		issue.Title = "RAM almost full"
		issue.Meaning = "When RAM runs out, the system moves data to the disk, which is many times slower."
		used("RAM")
		busiest("RAM")
		issue.Steps = []string{"Close programs and browser tabs you aren't using.", look}
	case slow.Disk:
		issue.Title = "Disk at 100%"
		issue.Meaning = "The disk was working flat out. Opening files and programs may have taken longer."
		used("disk")
		busiest("disk")
		issue.Steps = []string{"If this is a download, an update or a scan, wait until it finishes.", look}
	default:
		issue.Title = "CPU at 100%"
		issue.Meaning = "This is normal for gaming, video editing and installing. It's a problem only if nothing like that was going on."
		used("CPU")
		busiest("CPU")
		issue.Steps = []string{"If it's the program you were using then, do nothing.", look}
	}
	if name != "" && last.Reason != slow.Lag {
		issue.Title += ": " + name
	}
	if worst >= choking {
		issue.Weight = Notable
		issue.Facts = append(issue.Facts, fmt.Sprintf("Measurements were up to %s s late then, so the computer responded with a delay.", decimal(float64(worst)/1000)))
	}
	issue.Unknown = "The measurement shows what was busy and who used it the most, not why."
	for _, episode := range slices.Backward(found) {
		if len(issue.Records) == mostRecord {
			break
		}
		issue.Records = append(issue.Records, Record{time.UnixMilli(episode.From), "Blackbox measurement", []events.Field{
			{Name: "Duration", Value: length(episode.To - episode.From)},
			{Name: "Reason", Value: string(episode.Reason)},
			{Name: "Used the most by", Value: strings.TrimSpace(episode.Culprit + " " + amount(episode))},
			{Name: "On screen", Value: episode.Front},
		}})
	}
	return issue.complete()
}

func amount(episode slow.Episode) string {
	switch episode.Reason {
	case slow.Memory:
		return decimal(float64(episode.Share)/1024) + " GB"
	case slow.Disk:
		return decimal(float64(episode.Share)/1024) + " MB/s"
	}
	return share(int(episode.Share))
}
