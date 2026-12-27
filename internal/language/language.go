// Package language tłumaczy gotowe zdania na angielski. Źródła zostają po polsku, a en.json ma dla każdego zdania jego
// angielski odpowiednik. {} to miejsce na liczbę, nazwę albo następne zdanie. {2} w tłumaczeniu zmienia kolejność.
//
// To samo robi language.js w oknie. Oba muszą dawać ten sam wynik, czego pilnuje test.
package language

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

//go:embed en.json
var Dictionary []byte

type pattern struct {
	expression *regexp.Regexp
	piece      string // najdłuższy stały kawałek, szybko odrzuca niepasujące
	weight     int
	short      bool // np. „{} z {}”: pasuje prawie do wszystkiego, więc próbowany na końcu
	english    string
}

var (
	english  atomic.Bool
	exact    map[string]string
	patterns []pattern
	load     = sync.OnceFunc(prepare)

	hole     = regexp.MustCompile(`\{(\d?)\}`)
	number   = regexp.MustCompile(`^([\d\s.,–-]+)(\s)(\S.*)$`)
	clock    = regexp.MustCompile(`^(.*) o (\d{1,2}:\d\d(?::\d\d)?)$`)
	counted  = regexp.MustCompile(`^(.*) \((\d+)\)$`)
	aside    = regexp.MustCompile(`^(.*) \(([^()]*)\)$`)
	decimal  = regexp.MustCompile(`(\d),(\d{1,2}\s?(?:s|ms|V|W|MB|GB|TB|%|°C|GHz)(?:\PL|$))`)
	sentence = regexp.MustCompile(`[.!?] \p{Lu}`)
)

// Use wybiera język. „auto” znaczy polski na polskim systemie, a angielski na każdym innym.
func Use(name string) { english.Store(name == "en" || name == "auto" && !systemPolish()) }

func English() bool { return english.Load() }

func prepare() {
	var all map[string]string
	if json.Unmarshal(Dictionary, &all) != nil {
		return
	}
	exact = make(map[string]string, len(all))
	for polish, text := range all {
		polish = strings.ReplaceAll(polish, "\u00a0", " ")
		if !strings.Contains(polish, "{}") {
			exact[polish] = text
			continue
		}
		one := pattern{english: text}
		var expression strings.Builder
		for i, part := range strings.Split(polish, "{}") {
			if i > 0 {
				expression.WriteString(`([\s\S]*?)`)
			}
			expression.WriteString(regexp.QuoteMeta(part))
			one.weight += strings.IndexFunc(part, unicode.IsLetter) + 1 // same znaki przestankowe niczego nie mówią
			if len(part) > len(one.piece) {
				one.piece = part
			}
		}
		if one.weight == 0 {
			continue
		}
		one.weight = utf8.RuneCountInString(strings.ReplaceAll(polish, "{}", ""))
		letters := 0
		for _, sign := range strings.ReplaceAll(polish, "{}", "") {
			if unicode.IsLetter(sign) {
				letters++
			}
		}
		one.short = letters < 5 && !strings.ContainsAny(polish, "„(")
		one.expression = regexp.MustCompile(`^` + expression.String() + `$`)
		patterns = append(patterns, one)
	}
	slices.SortFunc(patterns, func(a, b pattern) int {
		if a.weight != b.weight {
			return b.weight - a.weight
		}
		return strings.Compare(a.english, b.english)
	})
}

// T oddaje zdanie w wybranym języku. Nieznane zostawia bez zmian.
func T(text string) string {
	if !English() || text == "" {
		return text
	}
	return Translate(text)
}

// Translate tłumaczy niezależnie od wybranego języka.
func Translate(text string) string {
	load()
	return translate(text, 8)
}

func translate(text string, depth int) string {
	core := strings.TrimSpace(text)
	if core == "" || depth == 0 {
		return text
	}
	start := strings.Index(text, core)
	result, _ := find(strings.ReplaceAll(core, "\u00a0", " "), depth)
	if result == "" {
		result = core
	}
	return text[:start] + decimal.ReplaceAllString(result, "$1.$2") + text[start+len(core):]
}

func find(text string, depth int) (string, bool) {
	if found, ok := exact[text]; ok {
		return found, true
	}
	if found, ok := exact[turn(text, unicode.ToUpper)]; ok {
		return turn(found, unicode.ToLower), true
	}
	if found, ok := exact[turn(text, unicode.ToLower)]; ok {
		return turn(found, unicode.ToUpper), true
	}
	if before, ended := strings.CutSuffix(text, "."); ended {
		if found, ok := exact[before]; ok {
			return found + ".", true
		}
	}
	if parts := number.FindStringSubmatch(text); parts != nil {
		if found, ok := exact[parts[3]]; ok {
			return parts[1] + parts[2] + found, true
		}
	}
	if parts := clock.FindStringSubmatch(text); parts != nil {
		return translate(parts[1], depth-1) + " at " + parts[2], true
	}
	if parts := counted.FindStringSubmatch(text); parts != nil {
		return translate(parts[1], depth-1) + " (" + parts[2] + ")", true
	}
	if parts := aside.FindStringSubmatch(text); parts != nil {
		if found, ok := exact[parts[1]]; ok {
			return found + " (" + translate(parts[2], depth-1) + ")", true
		}
	}
	if found, ok := match(text, depth, true, false); ok {
		return found, true
	}
	if found, ok := split(text, depth, group(sentences(text))); ok {
		return found, true
	}
	if found, ok := match(text, depth, false, false); ok {
		return found, true
	}
	if parts := aside.FindStringSubmatch(text); parts != nil {
		return translate(parts[1], depth-1) + " (" + translate(parts[2], depth-1) + ")", true
	}
	for _, separator := range []string{"; ", ": ", ", ", "\n"} {
		if strings.Contains(text, separator) {
			parts := strings.SplitAfter(text, separator)
			if found, ok := split(text, depth, parts); ok {
				return found, true
			}
		}
	}
	return match(text, depth, false, true)
}

// group skleja sąsiednie zdania, które w słowniku są jednym tekstem.
func group(parts []string) []string {
	var result []string
	for i := 0; i < len(parts); {
		next := i + 1
		for j := len(parts); j > i+1; j-- {
			together := strings.TrimSpace(strings.Join(parts[i:j], ""))
			_, known := exact[together]
			if !known {
				_, known = match(together, 1, true, false)
			}
			if known {
				next = j
				break
			}
		}
		result = append(result, strings.Join(parts[i:next], ""))
		i = next
	}
	return result
}

// match szuka wzoru. Przy whole żadne puste miejsce nie może połknąć granicy zdań.
func match(text string, depth int, whole, short bool) (string, bool) {
	for _, one := range patterns {
		if one.short != short || !strings.Contains(text, one.piece) {
			continue
		}
		parts := one.expression.FindStringSubmatch(text)
		if parts == nil || whole && slices.ContainsFunc(parts[1:], sentence.MatchString) {
			continue
		}
		next := 0
		return hole.ReplaceAllStringFunc(one.english, func(mark string) string {
			next++
			index := next
			if len(mark) == 3 {
				index = int(mark[1] - '0')
			}
			if index >= len(parts) {
				return ""
			}
			return translate(parts[index], depth-1)
		}), true
	}
	return "", false
}

func sentences(text string) []string {
	var parts []string
	for {
		at := sentence.FindStringIndex(text)
		if at == nil {
			return append(parts, text)
		}
		parts = append(parts, text[:at[0]+2])
		text = text[at[0]+2:]
	}
}

func split(text string, depth int, parts []string) (string, bool) {
	if len(parts) < 2 {
		return "", false
	}
	var whole strings.Builder
	for _, part := range parts {
		// Przecinek albo dwukropek należy do podziału, a nie do zdania.
		core := strings.TrimRight(part, ",:; \n")
		whole.WriteString(translate(core, depth-1) + part[len(core):])
	}
	return whole.String(), whole.String() != text
}

func turn(text string, to func(rune) rune) string {
	first, size := utf8.DecodeRuneInString(text)
	return string(to(first)) + text[size:]
}

// Lines tłumaczy dłuższy tekst wiersz po wierszu, a w wierszu komórka po komórce.
func Lines(text string) string {
	if !English() {
		return text
	}
	rows := strings.Split(text, "\n")
	for i, row := range rows {
		cells := strings.Split(row, "\t")
		for j, cell := range cells {
			core := strings.TrimLeft(cell, "-•*!~+ \r")
			cells[j] = cell[:len(cell)-len(core)] + T(core)
		}
		rows[i] = strings.Join(cells, "\t")
	}
	return strings.Join(rows, "\n")
}

type through struct {
	to   io.Writer
	rest []byte
}

// Through tłumaczy to, co przez niego przechodzi. Zdania muszą kończyć się nową linią.
func Through(to io.Writer) io.Writer { return &through{to: to} }

func (t *through) Write(content []byte) (int, error) {
	if !English() {
		return t.to.Write(content)
	}
	t.rest = append(t.rest, content...)
	end := bytes.LastIndexByte(t.rest, '\n') + 1
	if end == 0 {
		return len(content), nil
	}
	whole := string(t.rest[:end])
	translated := Translate(strings.TrimRight(whole, "\n")) // cała pomoc jest jednym tekstem
	if translated == strings.TrimRight(whole, "\n") {
		translated = strings.TrimRight(Lines(whole), "\n")
	}
	_, err := io.WriteString(t.to, translated+whole[len(strings.TrimRight(whole, "\n")):])
	t.rest = append(t.rest[:0], t.rest[end:]...)
	return len(content), err
}
