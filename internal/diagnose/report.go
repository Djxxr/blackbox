package diagnose

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var Strengths = map[Strength]string{Strong: "strong lead", Possible: "possible", Weak: "weak lead"}

func Report(issue Issue, from time.Time, system, home, computer string) string {
	var text strings.Builder
	line := func(format string, values ...any) { fmt.Fprintf(&text, format+"\n", values...) }
	line("%s", issue.Title)
	line("System: %s", system)
	line("Times since %s: %d, most recently %s", date(from), issue.Count, moment(time.UnixMilli(issue.Times[0])))
	line("\nWhat the system recorded and Blackbox measured:")
	for _, fact := range issue.Facts {
		line("- %s", fact)
	}
	line("\nPossible causes (leads, not certainty):")
	for _, cause := range issue.Causes {
		line("- %s (%s). %s", cause.Text, Strengths[cause.Strength], cause.Why)
	}
	if len(issue.Records) > 0 {
		record := issue.Records[0]
		line("\nNewest entry: %s, %s", record.Source, moment(record.Time))
		for _, field := range record.Fields {
			line("  %s: %s", field.Name, field.Value)
		}
	}
	line("\nBlackbox prepared this report from data on this computer.")
	return hide(hide(text.String(), computer, "‹computer›"), userOf(home), "‹user›")
}

func userOf(home string) string { return filepath.Base(strings.ReplaceAll(home, `\`, "/")) }

func hide(text, word, cover string) string {
	if len(word) < 3 || word == "root" {
		return text
	}
	whole := regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(word) + `($|[^\pL\pN])`)
	for range 2 {
		text = whole.ReplaceAllString(text, "${1}"+cover+"${2}")
	}
	return text
}
