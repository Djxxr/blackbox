// Package language translates finished sentences. The sources are in English, and pl.json and de.json hold the Polish and
// German counterpart of each sentence. {} marks the place of a number, a name or another sentence. {2} in a translation
// changes the order. "few|many" is chosen by the number before it, because Polish needs two plural forms.
//
// language.js does the same in the window. Both must give the same result, which a test checks.
package language

import (
	"bytes"
	"embed"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

//go:embed pl.json de.json
var files embed.FS

type pattern struct {
	expression *regexp.Regexp
	piece      string // the longest fixed part, quickly rejects texts that can't match
	weight     int
	short      bool // e.g. "{} of {}": it fits almost anything, so it is tried last
	key, text  string
}

// tongue is one language to translate into.
type tongue struct {
	code     string
	at       string // the word between a day and an hour
	nouns    bool   // nouns are capitalized, so the first letter can't be lowered blindly
	exact    map[string]string
	patterns []pattern
}

var (
	current atomic.Pointer[tongue] // nil means English
	tongues = map[string]func() *tongue{
		"pl": sync.OnceValue(func() *tongue { return prepare(tongue{code: "pl", at: "o"}) }),
		"de": sync.OnceValue(func() *tongue { return prepare(tongue{code: "de", at: "um", nouns: true}) }),
	}

	hole     = regexp.MustCompile(`\{(\d?)\}`)
	number   = regexp.MustCompile(`^([\d\s.,–-]+)(\s)(\S.*)$`)
	clock    = regexp.MustCompile(`^(.*) at (\d{1,2}:\d\d(?::\d\d)?)$`)
	counted  = regexp.MustCompile(`^(.*) \((\d+)\)$`)
	aside    = regexp.MustCompile(`^(.*) \(([^()]*)\)$`)
	decimal  = regexp.MustCompile(`(\d)\.(\d{1,2}\s?(?:s|ms|V|W|MB|GB|TB|%|°C|GHz)(?:\PL|$))`)
	sentence = regexp.MustCompile(`[.!?] \p{Lu}`)
)

// Use chooses the language. "auto" follows the system and falls back to English.
func Use(name string) {
	if name == "auto" {
		name = system()
	}
	if open := tongues[name]; open != nil {
		current.Store(open())
	} else {
		current.Store(nil)
	}
}

// Code is the current language, e.g. "en".
func Code() string {
	if to := current.Load(); to != nil {
		return to.code
	}
	return "en"
}

func English() bool { return current.Load() == nil }

// Dictionary gives the window the dictionary of the current language.
func Dictionary() []byte {
	content, err := files.ReadFile(Code() + ".json")
	if err != nil {
		return []byte("{}")
	}
	return content
}

func prepare(to tongue) *tongue {
	content, _ := files.ReadFile(to.code + ".json")
	var all map[string]string
	if json.Unmarshal(content, &all) != nil {
		return nil
	}
	to.exact = make(map[string]string, len(all))
	for key, text := range all {
		if !strings.Contains(key, "{}") {
			to.exact[key] = text
			continue
		}
		one := pattern{key: key, text: text}
		var expression strings.Builder
		for i, part := range strings.Split(key, "{}") {
			if i > 0 {
				expression.WriteString(`([\s\S]*?)`)
			}
			expression.WriteString(regexp.QuoteMeta(part))
			one.weight += strings.IndexFunc(part, unicode.IsLetter) + 1 // punctuation alone says nothing
			if len(part) > len(one.piece) {
				one.piece = part
			}
		}
		if one.weight == 0 {
			continue
		}
		one.weight = utf8.RuneCountInString(strings.ReplaceAll(key, "{}", ""))
		letters := 0
		for _, sign := range strings.ReplaceAll(key, "{}", "") {
			if unicode.IsLetter(sign) {
				letters++
			}
		}
		one.short = letters < 5 && !strings.ContainsAny(key, "“(")
		one.expression = regexp.MustCompile(`^` + expression.String() + `$`)
		to.patterns = append(to.patterns, one)
	}
	slices.SortFunc(to.patterns, func(a, b pattern) int {
		if a.weight != b.weight {
			return b.weight - a.weight
		}
		return strings.Compare(a.key, b.key)
	})
	return &to
}

// T gives the sentence in the chosen language. An unknown one stays as it is.
func T(text string) string {
	if to := current.Load(); to != nil && text != "" {
		return to.translate(text, 8)
	}
	return text
}

// Into translates regardless of the chosen language.
func Into(code, text string) string {
	if open := tongues[code]; open != nil {
		return open().translate(text, 8)
	}
	return text
}

func (to *tongue) translate(text string, depth int) string {
	core := strings.TrimSpace(text)
	if core == "" || depth == 0 {
		return text
	}
	start := strings.Index(text, core)
	result, _ := to.find(strings.ReplaceAll(core, "\u00a0", " "), depth)
	if result == "" {
		result = core
	}
	return text[:start] + decimal.ReplaceAllString(result, "$1,$2") + text[start+len(core):]
}

// form picks one of "few|many" by the number. Without a number the first one fits best.
func form(text, amount string) string {
	few, many, two := strings.Cut(text, "|")
	if !two {
		return text
	}
	amount = strings.Join(strings.FieldsFunc(amount, unicode.IsSpace), "")
	value, err := strconv.Atoi(amount)
	if err != nil || value%10 >= 2 && value%10 <= 4 && (value%100 < 12 || value%100 > 14) {
		return few
	}
	return many
}

func (to *tongue) known(text string) (string, bool) {
	found, ok := to.exact[text]
	return form(found, ""), ok
}

func (to *tongue) find(text string, depth int) (string, bool) {
	if found, ok := to.known(text); ok {
		return found, true
	}
	if found, ok := to.known(turn(text, unicode.ToUpper)); ok {
		if to.nouns {
			return found, true
		}
		return turn(found, unicode.ToLower), true
	}
	if found, ok := to.known(turn(text, unicode.ToLower)); ok {
		return turn(found, unicode.ToUpper), true
	}
	if before, ended := strings.CutSuffix(text, "."); ended {
		if found, ok := to.known(before); ok {
			return found + ".", true
		}
	}
	if parts := number.FindStringSubmatch(text); parts != nil {
		if found, ok := to.exact[parts[3]]; ok {
			return parts[1] + parts[2] + form(found, parts[1]), true
		}
	}
	if parts := clock.FindStringSubmatch(text); parts != nil {
		return to.translate(parts[1], depth-1) + " " + to.at + " " + parts[2], true
	}
	if parts := counted.FindStringSubmatch(text); parts != nil {
		return to.translate(parts[1], depth-1) + " (" + parts[2] + ")", true
	}
	if parts := aside.FindStringSubmatch(text); parts != nil {
		if found, ok := to.known(parts[1]); ok {
			return found + " (" + to.translate(parts[2], depth-1) + ")", true
		}
	}
	if found, ok := to.match(text, depth, true, false); ok {
		return found, true
	}
	if found, ok := to.split(text, depth, to.group(sentences(text))); ok {
		return found, true
	}
	if found, ok := to.match(text, depth, false, false); ok {
		return found, true
	}
	if parts := aside.FindStringSubmatch(text); parts != nil {
		return to.translate(parts[1], depth-1) + " (" + to.translate(parts[2], depth-1) + ")", true
	}
	for _, separator := range []string{"; ", ": ", ", ", "\n"} {
		if strings.Contains(text, separator) {
			parts := strings.SplitAfter(text, separator)
			if found, ok := to.split(text, depth, parts); ok {
				return found, true
			}
		}
	}
	return to.match(text, depth, false, true)
}

// group joins neighbouring sentences that are one text in the dictionary.
func (to *tongue) group(parts []string) []string {
	var result []string
	for i := 0; i < len(parts); {
		next := i + 1
		for j := len(parts); j > i+1; j-- {
			together := strings.TrimSpace(strings.Join(parts[i:j], ""))
			_, known := to.exact[together]
			if !known {
				_, known = to.match(together, 1, true, false)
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

// match looks for a pattern. With whole, no hole may swallow the end of a sentence.
func (to *tongue) match(text string, depth int, whole, short bool) (string, bool) {
	for _, one := range to.patterns {
		if one.short != short || !strings.Contains(text, one.piece) {
			continue
		}
		parts := one.expression.FindStringSubmatch(text)
		if parts == nil || whole && slices.ContainsFunc(parts[1:], sentence.MatchString) {
			continue
		}
		next := 0
		return hole.ReplaceAllStringFunc(form(one.text, leading(parts[1:])), func(mark string) string {
			next++
			index := next
			if len(mark) == 3 {
				index = int(mark[1] - '0')
			}
			if index >= len(parts) {
				return ""
			}
			return to.translate(parts[index], depth-1)
		}), true
	}
	return "", false
}

// leading is the number that starts the first hole with one.
func leading(parts []string) string {
	for _, part := range parts {
		if digits := strings.TrimLeft(part, "0123456789 \u00a0"); len(digits) < len(part) {
			return part[:len(part)-len(digits)]
		}
	}
	return ""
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

func (to *tongue) split(text string, depth int, parts []string) (string, bool) {
	if len(parts) < 2 {
		return "", false
	}
	var whole strings.Builder
	for _, part := range parts {
		// The comma or colon belongs to the split, not to the sentence.
		core := strings.TrimRight(part, ",:; \n")
		whole.WriteString(to.translate(core, depth-1) + part[len(core):])
	}
	return whole.String(), whole.String() != text
}

func turn(text string, to func(rune) rune) string {
	first, size := utf8.DecodeRuneInString(text)
	return string(to(first)) + text[size:]
}

// Lines translates a longer text row by row, and each row cell by cell.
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

// Through translates what passes through it. Sentences must end with a new line.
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
	translated := T(strings.TrimRight(whole, "\n")) // the whole help is one text
	if translated == strings.TrimRight(whole, "\n") {
		translated = strings.TrimRight(Lines(whole), "\n")
	}
	_, err := io.WriteString(t.to, translated+whole[len(strings.TrimRight(whole, "\n")):])
	t.rest = append(t.rest[:0], t.rest[end:]...)
	return len(content), err
}

// Original turns the text of an old recording, made when the sources were in Polish, into today's English.
func Original(text string) string {
	back := reversed()
	if found, ok := back[text]; ok {
		return found
	}
	parts := strings.Split(text, ", ")
	for i, part := range parts {
		if found, ok := back[part]; ok {
			parts[i] = found
		}
	}
	return strings.Join(parts, ", ")
}

var reversed = sync.OnceValue(func() map[string]string {
	back := map[string]string{"Włączona": "On", "Włączony": "On", "Wyłączona": "Off", "Wyłączony": "Off"}
	for english, text := range tongues["pl"]().exact {
		if before, ok := back[text]; !ok || english < before {
			back[text] = english
		}
	}
	return back
})
