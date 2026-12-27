package diagnose

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Strengths to siła poszlaki słowami.
var Strengths = map[Strength]string{Strong: "mocna poszlaka", Possible: "możliwe", Weak: "słaba poszlaka"}

// Report to opis kłopotu do wklejenia komuś, kto pomaga. Nazwa użytkownika i komputera są zasłonięte.
func Report(issue Issue, from time.Time, system, home, computer string) string {
	var text strings.Builder
	line := func(format string, values ...any) { fmt.Fprintf(&text, format+"\n", values...) }
	line("%s", issue.Title)
	line("System: %s", system)
	line("Ile razy od %s: %d, ostatnio %s", date(from), issue.Count, moment(time.UnixMilli(issue.Times[0])))
	line("\nCo zapisał system i zmierzył Blackbox:")
	for _, fact := range issue.Facts {
		line("- %s", fact)
	}
	line("\nMożliwe przyczyny (poszlaki, nie pewność):")
	for _, cause := range issue.Causes {
		line("- %s (%s). %s", cause.Text, Strengths[cause.Strength], cause.Why)
	}
	if len(issue.Records) > 0 {
		record := issue.Records[0]
		line("\nNajnowszy wpis: %s, %s", record.Source, moment(record.Time))
		for _, field := range record.Fields {
			line("  %s: %s", field.Name, field.Value)
		}
	}
	line("\nRaport przygotował Blackbox na podstawie danych z tego komputera.")
	return hide(hide(text.String(), computer, "‹komputer›"), userOf(home), "‹użytkownik›")
}

func userOf(home string) string { return filepath.Base(strings.ReplaceAll(home, `\`, "/")) }

// hide podmienia całe słowo bez względu na wielkość liter. Krótkie nazwy zostają,
// bo ich podmiana zniszczyłaby zwykły tekst, a niczego by nie ukryła.
func hide(text, word, cover string) string {
	if len(word) < 3 || word == "root" {
		return text
	}
	whole := regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(word) + `($|[^\pL\pN])`)
	for range 2 { // dwa słowa obok siebie dzielą znak pomiędzy nimi, więc drugie wymaga powtórki
		text = whole.ReplaceAllString(text, "${1}"+cover+"${2}")
	}
	return text
}
