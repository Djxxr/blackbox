package language

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const root = "../.."

func TestTranslate(t *testing.T) {
	for code, samples := range map[string]map[string]string{
		"pl": {
			"Today at 21:40":                    "Dzisiaj o 21:40",
			"today at 21:40":                    "dzisiaj o 21:40",
			"1\u00a0program":                    "1 program",
			"3\u00a0programs":                   "3 programy",
			"12\u00a0programs":                  "12 programów",
			"22\u00a0programs":                  "22 programy",
			"Since yesterday, 7 things changed": "Od wczoraj zmieniło się 7 rzeczy",
			"Since yesterday, 1 thing changed":  "Od wczoraj zmieniła się 1 rzecz",
			"2 issues need attention":           "2 sprawy wymagają uwagi",
			"5 issues need attention":           "5 spraw wymaga uwagi",
			"  Save  ":                          "  Zapisz  ",
			"notepad++.exe":                     "notepad++.exe",
			`C:\Games\Disk`:                     `C:\Games\Disk`,
			"Uninstall Steam?":                  "Odinstalować Steam?",
			"3.5 GB":                            "3,5 GB",
			"since 20 December, the disk has reallocated 3 newly damaged sectors": "od 20 grudnia dysk odłożył 3 nowych uszkodzonych sektorów",
		},
		"de": {
			"Today at 21:40":   "Heute um 21:40",
			"today at 21:40":   "heute um 21:40",
			"1\u00a0program":   "1 Programm",
			"3\u00a0programs":  "3 Programme",
			"  Save  ":         "  Speichern  ",
			"notepad++.exe":    "notepad++.exe",
			"Uninstall Steam?": "Steam deinstallieren?",
			"3.5 GB":           "3,5 GB",
			"20 December":      "20. Dezember",
		},
	} {
		for text, want := range samples {
			if got := Into(code, text); got != want {
				t.Errorf("%s %q: %q, want %q", code, text, got, want)
			}
		}
	}
}

func TestChoosingALanguage(t *testing.T) {
	defer Use("en")
	for name, want := range map[string]string{"en": "Save", "pl": "Zapisz", "de": "Speichern", "xx": "Save"} {
		if Use(name); T("Save") != want {
			t.Errorf("%s: %q", name, T("Save"))
		}
	}
}

func TestOriginal(t *testing.T) {
	for old, want := range map[string]string{"automatycznie, C:\\a.exe": "automatically, C:\\a.exe", "Steam": "Steam", "Płyta główna": "Motherboard"} {
		if got := Original(old); got != want {
			t.Errorf("%q: %q", old, got)
		}
	}
}

func dictionaries(t *testing.T) map[string]map[string]string {
	all := map[string]map[string]string{}
	for code := range tongues {
		content, _ := files.ReadFile(code + ".json")
		var one map[string]string
		if err := json.Unmarshal(content, &one); err != nil {
			t.Fatal(code, err)
		}
		all[code] = one
	}
	return all
}

func TestMarksMatch(t *testing.T) {
	for code, all := range dictionaries(t) {
		for key, text := range all {
			for _, form := range strings.Split(text, "|") {
				if strings.Count(key, "{}") != len(hole.FindAllString(form, -1)) {
					t.Errorf("%s, different number of places: %q", code, key)
				}
			}
		}
	}
}

// The window and Go have their own copies of the same rules. This test makes sure they don't drift apart.
func TestWindowAgrees(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	source, _ := os.ReadFile(root + "/internal/web/ui/language.js")
	program, _, _ := strings.Cut(string(source), "const ATTRIBUTES")
	var samples []string
	for _, text := range literals(t) {
		samples = append(samples, fill(text), "Disk. "+fill(text), fill(text)+", "+fill(text), "4 "+fill(text), strings.ReplaceAll(text, "{}", "7"))
	}
	input, _ := json.Marshal(samples)
	for code := range tongues {
		run := strings.Replace(program, "document.documentElement.lang", strconv.Quote(code), 1) + `
import { readFileSync } from "node:fs";
prepare(JSON.parse(readFileSync("` + code + `.json", "utf8")));
console.log(JSON.stringify(JSON.parse(readFileSync(0, "utf8")).map((text) => t(text))));`
		command := exec.Command(node, "--input-type=module", "-e", run)
		command.Stdin = strings.NewReader(string(input))
		command.Stderr = os.Stderr
		output, err := command.Output()
		if err != nil {
			t.Fatal(err)
		}
		var window []string
		if err := json.Unmarshal(output, &window); err != nil {
			t.Fatal(err)
		}
		wrong := 0
		for i, text := range samples {
			if here := Into(code, text); here != window[i] && wrong < 10 {
				wrong++
				t.Errorf("%s %q\n  Go:     %q\n  window: %q", code, text, here, window[i])
			}
		}
	}
}

var (
	letters = regexp.MustCompile(`\pL{3,}`)
	verb    = regexp.MustCompile(`%[-+#0]*[0-9*]*(\.[0-9]+)?[a-zA-Z]`)
	polish  = regexp.MustCompile(`[ąćęłńóśźżĄĆĘŁŃÓŚŹŻ]`)
	// Polish on purpose: words from the Polish Windows, the language's own name, a system file.
	// A sentence: starts with a capital letter, has at least three words and ends like a sentence.
	visible = regexp.MustCompile(`^\p{Lu}\pL*['’]?\pL* [^{}<>\\/]*\pL{2,} .*\pL{2,}.*[.?]$`)
	exempt  = regexp.MustCompile(`^\(\?i\)|^\^|^\[(Unit|Desktop Entry)\]|^#version|^Polski$`)
)

func fill(text string) string { return strings.ReplaceAll(text, "{}", "X7") }

// TestSourcesAreInEnglish finds sentences that would stay in Polish in every language.
func TestSourcesAreInEnglish(t *testing.T) {
	for _, text := range everything(t) {
		if polish.MatchString(text) && !exempt.MatchString(text) && !old[text] {
			t.Errorf("Polish in the sources: %q", text)
		}
	}
}

// TestNothingMissing checks that every sentence known in one language is known in the others.
func TestNothingMissing(t *testing.T) {
	all := dictionaries(t)
	for key := range all["pl"] {
		if _, ok := all["de"][key]; !ok && !same[key] {
			t.Errorf("missing in de.json: %q", key)
		}
	}
	for key := range all["de"] {
		if _, ok := all["pl"][key]; !ok && !same[key] {
			t.Errorf("missing in pl.json: %q", key)
		}
	}
	for _, text := range literals(t) {
		for code := range tongues {
			if _, listed := all[code][strings.TrimSpace(text)]; !listed && !same[text] && Into(code, fill(text)) == fill(text) {
				t.Errorf("missing in %s.json: %q", code, text)
			}
		}
	}
}

// literals gives the texts the window and terminal may show: whole sentences and those the dictionaries know.
func literals(t *testing.T) []string {
	known := dictionaries(t)["pl"]
	return collect(t, func(text string) bool {
		_, ok := known[strings.TrimSpace(text)]
		return (ok || visible.MatchString(text)) && !exempt.MatchString(text)
	})
}

func everything(t *testing.T) []string { return collect(t, func(string) bool { return true }) }

func collect(t *testing.T, keep func(string) bool) []string {
	t.Helper()
	seen := map[string]bool{}
	var all []string
	add := func(text string) {
		if keep(text) && !seen[text] {
			seen[text] = true
			all = append(all, text)
		}
	}
	filepath.WalkDir(root, func(path string, entry fs.DirEntry, _ error) error {
		if entry.IsDir() && (entry.Name() == "tools" || entry.Name() == ".git") {
			return filepath.SkipDir
		}
		switch {
		case strings.HasSuffix(path, ".js"):
			content, _ := os.ReadFile(path)
			fromScript(string(content), add)
		case strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") && entry.Name() != "old.go":
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			fromGo(file, add)
		}
		return nil
	})
	if len(all) < 1500 {
		t.Fatalf("too few sentences in the sources: %d", len(all))
	}
	return all
}

func fromGo(file *ast.File, add func(string)) {
	done := map[ast.Node]bool{}
	var whole func(ast.Expr) string
	whole = func(node ast.Expr) string {
		switch node := node.(type) {
		case *ast.BasicLit:
			if node.Kind == token.STRING {
				done[node] = true
				text, _ := strconv.Unquote(node.Value)
				return text
			}
		case *ast.BinaryExpr:
			if node.Op == token.ADD {
				done[node] = true
				return whole(node.X) + whole(node.Y)
			}
		case *ast.ParenExpr:
			return whole(node.X)
		}
		return "{}"
	}
	ast.Inspect(file, func(node ast.Node) bool {
		if one, ok := node.(ast.Expr); ok && !done[node] {
			switch node.(type) {
			case *ast.BasicLit, *ast.BinaryExpr:
				text := strings.ReplaceAll(whole(one), "%%", "\x00")
				add(strings.ReplaceAll(verb.ReplaceAllString(text, "{}"), "\x00", "%"))
			}
		}
		return true
	})
}

// fromScript takes texts out of JS together with templates inside templates. It is enough for the files of this window.
func fromScript(source string, add func(string)) {
	var code func(i int, end byte) int
	code = func(i int, end byte) int {
		for depth := 0; i < len(source); i++ {
			switch c := source[i]; {
			case c == '/' && i+1 < len(source) && source[i+1] == '/':
				for i < len(source) && source[i] != '\n' {
					i++
				}
			case c == '/' && i+1 < len(source) && source[i+1] == '*':
				i += strings.Index(source[i:], "*/") + 1
			case c == '"':
				start := i
				for i++; source[i] != '"' && source[i] != '\n'; i++ {
					if source[i] == '\\' {
						i++
					}
				}
				if text, err := strconv.Unquote(source[start : i+1]); err == nil {
					add(text)
				}
			case c == '`':
				var text strings.Builder
				for i++; source[i] != '`'; i++ {
					if source[i] == '$' && source[i+1] == '{' {
						i = code(i+2, '}')
						text.WriteString("{}")
						continue
					}
					if source[i] == '\\' {
						i++
					}
					text.WriteByte(source[i])
				}
				add(text.String())
			case c == '{':
				depth++
			case c == '}':
				if depth == 0 && end == '}' {
					return i
				}
				depth--
			}
		}
		return i
	}
	code(0, 0)
}

// same holds texts that need no entry: month names are translated together with the day, and one is a quote from Windows.
var same = map[string]bool{
	"January": true, "February": true, "March": true, "April": true, "May": true, "June": true, "July": true, "August": true, "September": true,
	"October": true, "November": true, "December": true, "The IO operation at logical block address 0x2a4c10 for Disk 0 was retried.": true,
}

// old holds the Polish words by which Blackbox recognizes its own recordings from before version 1.4, and the name of the language.
var old = map[string]bool{
	"wyłączony: ": true, "wyłączone: ": true, "Włączona": true, "Włączony": true, "Wyłączona": true, "Wyłączony": true,
	"Pobór mocy": true, "Średni zegar": true, "Napięcie": true, "Wybierz język": true,
}
