package diagnose

import (
	"fmt"
	"slices"
	"strings"

	"blackbox/internal/deep"
)

// Crashes porównuje minidumpy ze sobą. Jeden Blue Screen mówi mało, a powtarzający się plik mówi dużo.
type Crashes struct {
	Dumps []deep.Dump `json:"dumps"`
	Title string      `json:"title"`
	Lines []string    `json:"lines"`
}

func Compare(report *deep.Report) *Crashes {
	if report == nil || len(report.Dumps) == 0 {
		return nil
	}
	result := &Crashes{Dumps: report.Dumps, Lines: []string{}}
	total := len(report.Dumps)
	faulty, onStack, codes := map[string]int{}, map[string]int{}, map[string]int{}
	for _, dump := range report.Dumps {
		codes[dump.Code]++
		if dump.Module != "" && !dump.Kernel {
			faulty[strings.ToLower(dump.Module)]++
		}
		seen := map[string]bool{}
		for _, name := range append([]string{dump.Module}, dump.Stack...) {
			if name = strings.ToLower(name); name != "" && !seen[name] && !deep.Windows(name) {
				seen[name] = true
				onStack[name]++
			}
		}
	}
	best := func(counts map[string]int) (string, int) {
		names := []string{}
		for name := range counts {
			names = append(names, name)
		}
		slices.Sort(names)
		top := ""
		for _, name := range names {
			if counts[name] > counts[top] {
				top = name
			}
		}
		return top, counts[top]
	}
	module, times := best(faulty)
	stacked, seen := best(onStack)
	code, same := best(codes)
	switch {
	case times >= 2:
		result.Title = fmt.Sprintf("Powtarza się %s: %d z %d", module, times, total)
		result.Lines = append(result.Lines, "Błąd wystąpił w kodzie tego samego sterownika. To najmocniejsza poszlaka, jaką daje minidump.")
	case seen >= 2:
		result.Title = fmt.Sprintf("Na stosie powtarza się %s: %d z %d", stacked, seen, total)
		result.Lines = append(result.Lines, "Ten sterownik pracował tuż przed Blue Screenem, ale błąd wystąpił gdzie indziej. Mógł zepsuć dane komuś innemu albo tylko być obok.")
	case total == 1 && module != "":
		result.Title = "Jedyny minidump wskazuje na " + module
		result.Lines = append(result.Lines, "Przy jednym Blue Screenie nie ma z czym porównać. Jeśli wróci, sprawdź, czy wskaże to samo.")
	case total >= 3 && len(codes) >= 3:
		result.Title = "Za każdym razem coś innego"
		result.Lines = append(result.Lines, "Różne kody i różne sterowniki częściej oznaczają RAM, zasilacz albo overclocking niż jeden zepsuty sterownik.")
	default:
		result.Title = "Minidumpy nie wskazują jednego sterownika"
	}
	if total >= 2 && same >= 2 {
		result.Lines = append(result.Lines, fmt.Sprintf("Kod %s powtórzył się %d razy na %d.", code, same, total))
	}
	return result
}
