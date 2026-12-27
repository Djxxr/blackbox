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

	seen := fmt.Sprintf("Blackbox zmierzył to %s, ostatnio %s.", times(len(found)), moment(time.UnixMilli(last.From)))
	if longest >= 1000 {
		seen += " Najdłużej trwało " + length(longest) + "."
	}
	issue.Facts = append(issue.Facts, seen)
	used := func(what string) {
		if name != "" {
			issue.Facts = append(issue.Facts, "Ostatnim razem "+what+" najwięcej używał program "+name+": "+amount(last)+".")
		}
	}
	busiest := func(what string) {
		if name != "" {
			issue.Causes = append(issue.Causes, Cause{"Program " + name, Possible, "Używał wtedy " + what + " najwięcej. To nie znaczy, że działał źle."})
		}
	}
	look := "Obejrzyj tę chwilę na Timeline: widać, co pracowało i co zmieniło się wcześniej."
	switch last.Reason {
	case slow.Lag:
		issue.Weight = Notable
		issue.Title = "System freeze"
		issue.Meaning = "Komputer na chwilę przestał nadążać. Blackbox mierzy co kilka sekund i tu nie dostał na to czasu, więc inne programy najpewniej też czekały."
		used("CPU")
		busiest("CPU")
		issue.Causes = append(issue.Causes, Cause{"Sterownik albo dysk, na który system czekał", Weak, "Takiego czekania nie widać w zużyciu programów."})
		issue.Steps = []string{look, "Sprawdź na liście kłopotów, czy w tym samym czasie nie ma wpisu o dysku albo GPU."}
	case slow.Memory:
		issue.Weight = Notable
		issue.Title = "RAM prawie pełny"
		issue.Meaning = "Gdy kończy się RAM, system przenosi dane na dysk, a to jest wiele razy wolniejsze."
		used("RAM-u")
		busiest("RAM-u")
		issue.Steps = []string{"Zamknij programy, których nie używasz, i karty w przeglądarce.", look}
	case slow.Disk:
		issue.Title = "Dysk na 100%"
		issue.Meaning = "Dysk pracował cały czas na pełnych obrotach. Otwieranie plików i programów mogło trwać dłużej."
		used("dysku")
		busiest("dysku")
		issue.Steps = []string{"Jeśli to pobieranie, aktualizacja albo skanowanie, poczekaj, aż się skończy.", look}
	default:
		issue.Title = "CPU na 100%"
		issue.Meaning = "To normalne przy grach, montażu filmów i instalowaniu. Kłopotem jest dopiero wtedy, gdy nic takiego nie robiono."
		used("CPU")
		busiest("CPU")
		issue.Steps = []string{"Jeśli to program, którego wtedy używano, nic nie rób.", look}
	}
	if name != "" && last.Reason != slow.Lag {
		issue.Title += ": " + name
	}
	if worst >= choking {
		issue.Weight = Notable
		issue.Facts = append(issue.Facts, fmt.Sprintf("Pomiary spóźniały się wtedy nawet o %s s, więc komputer reagował z opóźnieniem.", decimal(float64(worst)/1000)))
	}
	issue.Unknown = "Pomiar pokazuje, co było zajęte i kto używał tego najwięcej, a nie dlaczego."
	for _, episode := range slices.Backward(found) {
		if len(issue.Records) == mostRecord {
			break
		}
		issue.Records = append(issue.Records, Record{time.UnixMilli(episode.From), "pomiar Blackboxa", []events.Field{
			{Name: "Czas trwania", Value: length(episode.To - episode.From)},
			{Name: "Powód", Value: string(episode.Reason)},
			{Name: "Najwięcej używał", Value: strings.TrimSpace(episode.Culprit + " " + amount(episode))},
			{Name: "Na ekranie", Value: episode.Front},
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
