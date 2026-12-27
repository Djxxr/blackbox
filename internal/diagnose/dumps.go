package diagnose

import (
	"fmt"
	"slices"
	"strings"

	"blackbox/internal/deep"
)

// Crashes compares minidumps with each other. One Blue Screen says little, a repeating file says a lot.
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
		result.Title = fmt.Sprintf("%s keeps coming up: %d of %d", module, times, total)
		result.Lines = append(result.Lines, "The error occurred in the code of the same driver. This is the strongest lead a minidump gives.")
	case seen >= 2:
		result.Title = fmt.Sprintf("%s keeps coming up on the stack: %d of %d", stacked, seen, total)
		result.Lines = append(result.Lines, "This driver was working right before the Blue Screen, but the error occurred elsewhere. It may have corrupted data for something else, or just been nearby.")
	case total == 1 && module != "":
		result.Title = "The only minidump points to " + module
		result.Lines = append(result.Lines, "With one Blue Screen there is nothing to compare. If it comes back, check whether it points to the same thing.")
	case total >= 3 && len(codes) >= 3:
		result.Title = "Something different every time"
		result.Lines = append(result.Lines, "Different codes and different drivers more often mean RAM, the power supply or overclocking than one faulty driver.")
	default:
		result.Title = "The minidumps don't point to one driver"
	}
	if total >= 2 && same >= 2 {
		result.Lines = append(result.Lines, fmt.Sprintf("Code %s came up %d times out of %d.", code, same, total))
	}
	return result
}
