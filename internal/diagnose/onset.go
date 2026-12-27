package diagnose

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Onset mówi, od kiedy kłopot wraca, i co zmieniło się tuż przed nim.
type Onset struct {
	At       int64     `json:"at"`       // pierwszy raz po spokojnym okresie
	Quiet    int       `json:"quiet"`    // ile dni wcześniej było spokojnie
	After    int       `json:"after"`    // ile razy od tamtej pory
	Days     int       `json:"days"`     // przez ile dni
	Suspects []Suspect `json:"suspects"` // zmiany sprzed początku, od najmocniejszej
	Note     string    `json:"note"`
}

// Suspect to zmiana z argumentami w obie strony.
type Suspect struct {
	Time     int64    `json:"time"`
	Title    string   `json:"title"`
	Strength Strength `json:"strength"`
	For      []string `json:"for"`
	Against  []string `json:"against"`
	points   int
	fits     bool // z nazwy pasuje do kłopotu
}

const (
	quietDays    = 7
	quietSingle  = 14
	suspectFrom  = 7 * 24 * time.Hour
	mostSuspects = 4
	fewChanges   = 3
	oneDay       = 24 * time.Hour
)

// Słowa, po których widać, że zmiana dotyczy tej samej części co kłopot.
var related = map[Part][]string{
	GPU:    {"nvidia", "geforce", "radeon", "amd software", "graphics", "display", "directx"},
	Disk:   {"disk", "dysk", "nvme", "storage", "ahci", "intel rst", "ssd"},
	Board:  {"bios", "chipset", "firmware", "uefi"},
	Power:  {"bios", "chipset", "firmware", "zasilania", "power"},
	RAM:    {"bios", "ram", "xmp", "expo"},
	CPU:    {"bios", "chipset", "microcode", "ryzen master"},
	System: {"sterownik", "driver", "kompilacja", "windows", "kernel", "linux", "kb5"},
}

// onset liczy początek z wszystkich znanych wystąpień, od najstarszego. `known` to chwila, od której w ogóle coś wiadomo.
func onset(times []time.Time, known time.Time, changes []Change, part Part, program string, now time.Time) *Onset {
	if len(times) == 0 || known.IsZero() {
		return nil
	}
	start, quiet := -1, time.Duration(0)
	previous := known
	for i, at := range times { // ostatni początek po dostatecznie długim spokoju
		gap := at.Sub(previous)
		if gap >= quietDays*oneDay && (len(times)-i >= 2 || gap >= quietSingle*oneDay) {
			start, quiet = i, gap
		}
		previous = at
	}
	if start < 0 {
		return nil
	}
	first := times[start]
	result := &Onset{At: first.UnixMilli(), Quiet: int(quiet / oneDay), After: len(times) - start, Days: max(1, int(now.Sub(first)/oneDay)), Suspects: []Suspect{}}
	var window []Change
	for _, change := range changes {
		if change.Time.Before(first) && change.Time.After(first.Add(-suspectFrom)) {
			window = append(window, change)
		}
	}
	for _, change := range window {
		suspect := Suspect{Time: change.Time.UnixMilli(), Title: change.Title, For: []string{}, Against: []string{}, Strength: Weak}
		if change.Detail != "" {
			suspect.Title += ": " + change.Detail
		}
		text := strings.ToLower(change.Title + " " + change.Detail)
		points := 0
		name := strings.ToLower(strings.TrimSuffix(program, ".exe"))
		switch {
		case len(name) >= 3 && strings.Contains(text, name):
			points += 2
			suspect.For = append(suspect.For, "Dotyczy tego samego programu.")
		case slices.ContainsFunc(related[part], func(word string) bool { return strings.Contains(text, word) }):
			points += 2
			suspect.For = append(suspect.For, "Dotyczy tej samej części komputera.")
		default:
			points--
			suspect.Against = append(suspect.Against, "Z nazwy nie widać związku z tą częścią komputera.")
		}
		wait := first.Sub(change.Time)
		if wait <= 2*oneDay {
			points++
			suspect.For = append(suspect.For, "Kłopot pojawił się "+after(wait)+" później.")
		} else {
			suspect.Against = append(suspect.Against, "Do pierwszego razu minęło jeszcze "+after(wait)+".")
		}
		others := 0
		for _, other := range window {
			if other != change && other.Time.Sub(change.Time).Abs() < 2*oneDay {
				others++
			}
		}
		if others == 0 {
			points++
			suspect.For = append(suspect.For, "W tych dniach nic innego się nie zmieniło.")
		} else {
			suspect.Against = append(suspect.Against, fmt.Sprintf("W tych samych dniach zmieniło się jeszcze: %d. Nie da się ich rozdzielić samą datą.", others))
		}
		earlier, later := 0, 0
		for _, other := range changes { // ta sama rzecz zmieniała się też kiedy indziej
			if other == change || other.Title != change.Title || family(other.Detail) != family(change.Detail) {
				continue
			}
			if other.Time.Before(first.Add(-suspectFrom)) {
				earlier++
			} else if other.Time.After(first) && slices.ContainsFunc(times, func(at time.Time) bool { return at.After(other.Time.Add(oneDay)) }) {
				later++
			}
		}
		if earlier > 0 {
			points--
			suspect.Against = append(suspect.Against, "Wcześniej zmieniało się to samo i nic się nie działo.")
		}
		if later > 0 {
			points--
			suspect.Against = append(suspect.Against, "Potem zmieniło się to jeszcze raz, a kłopot dalej wraca.")
		}
		if result.After >= 3 && points >= 4 {
			suspect.Strength = Strong
		} else if points >= 2 {
			suspect.Strength = Possible
		}
		suspect.points, suspect.fits = points, points > 0 && len(suspect.For) > 0 && strings.HasPrefix(suspect.For[0], "Dotyczy")
		result.Suspects = append(result.Suspects, suspect)
	}
	order := map[Strength]int{Strong: 0, Possible: 1, Weak: 2}
	slices.SortStableFunc(result.Suspects, func(a, b Suspect) int {
		return cmp.Or(cmp.Compare(order[a.Strength], order[b.Strength]), cmp.Compare(b.points, a.points), cmp.Compare(b.Time, a.Time))
	})
	all := len(result.Suspects)
	if all > fewChanges { // przy wielu zmianach naraz te bez związku tylko zasłaniają resztę
		result.Suspects = slices.DeleteFunc(result.Suspects, func(suspect Suspect) bool { return !suspect.fits })
	}
	result.Suspects = result.Suspects[:min(len(result.Suspects), mostSuspects)]
	hidden := all - len(result.Suspects)
	switch {
	case all == 0:
		result.Note = "W tygodniu przed pierwszym razem Blackbox nie zapisał żadnej zmiany w systemie. To kieruje uwagę na sprzęt, temperaturę albo coś, czego nie nagrywa."
	case hidden > 0:
		result.Note = fmt.Sprintf("Tydzień wcześniej zmieniło się też %d innych rzeczy, które z nazwy nie pasują do kłopotu. Są w System, Changes. Kolejność w czasie to poszlaka, a nie dowód.", hidden)
	default:
		result.Note = "Kolejność w czasie to poszlaka, a nie dowód. Najpewniej sprawdzisz to, cofając jedną zmianę i czekając, czy kłopot wróci."
	}
	return result
}

// family skraca opis do nazwy, żeby dwie wersje tego samego sterownika były tą samą rzeczą.
func family(detail string) string {
	fields := strings.FieldsFunc(strings.ToLower(detail), func(r rune) bool { return r == ' ' || r == ',' || r == '(' })
	words := []string{}
	for _, word := range fields {
		if !strings.ContainsAny(word, "0123456789") {
			words = append(words, word)
		}
	}
	return strings.Join(words, " ")
}

func after(length time.Duration) string {
	switch hours := int(length.Hours()); {
	case hours < 1:
		return "mniej niż godzinę"
	case hours < 5:
		return fmt.Sprintf("%d godz.", hours)
	case hours < 36:
		return fmt.Sprintf("około %d godz.", hours)
	default:
		return fmt.Sprintf("%d dni", int(length.Hours()/24+0.5))
	}
}
