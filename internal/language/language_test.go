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
	for polish, want := range map[string]string{
		"Dzisiaj o 21:40":                  "Today at 21:40",
		"dzisiaj o 21:40":                  "today at 21:40",
		"3\u00a0programy":                  "3 programs",
		"Od wczoraj zmieniło się 7 rzeczy": "Since yesterday, 7 things changed",
		"  Zapisz  ":                       "  Save  ",
		"notepad++.exe":                    "notepad++.exe",
		"C:\\Gry\\Dysk":                    "C:\\Gry\\Dysk",
		"Odinstalować Steam?":              "Uninstall Steam?",
		"od 20 grudnia dysk odłożył 3 nowych uszkodzonych sektorów": "the disk has reallocated 3 newly damaged sectors since 20 December",
	} {
		if got := Translate(polish); got != want {
			t.Errorf("%q: %q, a miało być %q", polish, got, want)
		}
	}
}

func TestMarksMatch(t *testing.T) {
	var all map[string]string
	if err := json.Unmarshal(Dictionary, &all); err != nil {
		t.Fatal(err)
	}
	for polish, text := range all {
		if strings.Count(polish, "{}") != len(hole.FindAllString(text, -1)) {
			t.Errorf("inna liczba miejsc: %q", polish)
		}
	}
}

// Okno i Go mają własne kopie tych samych zasad. Ten test pilnuje, żeby się nie rozeszły.
func TestWindowAgrees(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("brak node")
	}
	source, _ := os.ReadFile(root + "/internal/web/ui/language.js")
	program, _, _ := strings.Cut(string(source), "const ATTRIBUTES")
	program = strings.Replace(program, `document.documentElement.lang === "en"`, "true", 1)
	var samples []string
	for _, text := range literals(t) {
		samples = append(samples, fill(text), "Dysk. "+fill(text), fill(text)+", "+fill(text))
	}
	input, _ := json.Marshal(samples)
	program += `
import { readFileSync } from "node:fs";
prepare(JSON.parse(readFileSync("en.json", "utf8")));
console.log(JSON.stringify(JSON.parse(readFileSync(0, "utf8")).map((text) => t(text))));`
	command := exec.Command(node, "--input-type=module", "-e", program)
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
		if here := Translate(text); here != window[i] && wrong < 10 {
			wrong++
			t.Errorf("%q\n  Go:   %q\n  okno: %q", text, here, window[i])
		}
	}
}

var (
	polish = regexp.MustCompile(`[ąćęłńóśźżĄĆĘŁŃÓŚŹŻ]`)
	words  = regexp.MustCompile(`(?i)(^|[^\pL])(albo|ale|bez|brak|co|czas|czy|dla|dni|dodaj|dysk|dyski|folder[yu]|gdy|gra|gry|jak|jest|lub|na|nad|nie|nowa|nowe|nowy|od|ostatni[ao]?|pod|pliki|po|praca|program[yu]|razem|razy|sam|stan|system[ue]|tego|temu|teraz|trwa|tylko|tym|usuwam|wolne|wolno|wszystkie|wszystko|za|zmiana|zmiany)($|[^\pL])`)
	verb   = regexp.MustCompile(`%[-+# 0]*[0-9*]*(\.[0-9]+)?[a-zA-Z]`)
	// Zostają po polsku: nazwy grup z polskiego Windowsa, wzory i pliki systemowe.
	exempt = regexp.MustCompile(`^\(\?i\)|^\^|\\pL|^\[(Unit|Desktop Entry)\]|^#version|Polski|Language / Język`)
)

func fill(text string) string { return strings.ReplaceAll(text, "{}", "X7") }

// TestNothingMissing szuka polskich zdań, które w angielskiej wersji zostałyby po polsku.
func TestNothingMissing(t *testing.T) {
	for _, text := range literals(t) {
		if got := Translate(fill(text)); polish.MatchString(got) || words.MatchString(got) {
			t.Errorf("brak w en.json: %q", text)
		}
	}
}

func literals(t *testing.T) []string {
	t.Helper()
	seen := map[string]bool{}
	var all []string
	add := func(text string) {
		if (polish.MatchString(text) || words.MatchString(text)) && !exempt.MatchString(text) && !seen[text] {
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
		case strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go"):
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			fromGo(file, add)
		}
		return nil
	})
	if len(all) < 1500 {
		t.Fatalf("za mało zdań w źródłach: %d", len(all))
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

// fromScript wyciąga teksty z JS razem z szablonami jeden w drugim. Wystarcza do plików tego okna.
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
