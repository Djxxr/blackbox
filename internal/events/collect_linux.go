package events

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"blackbox/internal/run"
)

const coredump = "MESSAGE_ID=fc2e22bc6ee647b6b90729ab34a250b1"

// Wpisy jądra, które coś tłumaczą. Reszta to setki linii bez znaczenia dla użytkownika.
var kernelPatterns = []struct {
	pattern *regexp.Regexp
	kind    Kind
	exact   Type
	title   string
}{
	{regexp.MustCompile(`Out of memory: Killed process \d+ \((.+?)\)`), Crash, OutOfMemory, "Zabrakło RAM-u, system zamknął: "},
	{regexp.MustCompile(`(NVRM: Xid.*)`), Hardware, GraphicsReset, "Błąd sterownika NVIDIA (Xid)"},
	{regexp.MustCompile(`(amdgpu.*(?:ring .* timeout|GPU reset).*)`), Hardware, GraphicsReset, "Reset GPU AMD"},
	{regexp.MustCompile(`(i915.*GPU HANG.*)`), Hardware, GraphicsReset, "GPU hang Intel"},
	{regexp.MustCompile(`(I/O error, dev \w+)`), Hardware, DiskErrors, "Błąd I/O dysku"},
	{regexp.MustCompile(`((?:EXT4-fs|BTRFS|XFS).*error.*)`), Hardware, FilesDamaged, "Uszkodzony system plików"},
	{regexp.MustCompile(`(mce: .*Hardware Error.*)`), Hardware, HardwareError, "Błąd sprzętu (MCE)"},
}

func collect(from time.Time) ([]Event, error) {
	since := "--since=@" + strconv.FormatInt(from.Unix(), 10)
	var found []Event
	output, failure := run.Output("journalctl", "-o", "json", "--no-pager", since, "-k", "-p", "err")
	if failure == nil {
		found = append(found, parseKernel(output)...)
	}
	if output, err := run.Output("journalctl", "-o", "json", "--no-pager", since, coredump); err == nil {
		for _, line := range journal(output) {
			if name := line.text("COREDUMP_COMM"); name != "" {
				found = append(found, Event{
					Time: line.time(), Kind: Crash, Type: AppCrash, Title: "Crash: " + name, Detail: line.text("COREDUMP_SIGNAL_NAME"),
					Program: name, Code: line.text("COREDUMP_SIGNAL_NAME"), Source: "systemd-coredump",
					Raw: line.fields("COREDUMP_EXE", "COREDUMP_SIGNAL_NAME", "COREDUMP_FILENAME"),
				})
			}
		}
	}
	if output, err := run.Output("journalctl", "--list-boots", "-o", "json", "--no-pager"); err == nil {
		var boots []struct {
			First int64 `json:"first_entry"`
		}
		json.Unmarshal(output, &boots)
		for _, boot := range boots {
			found = append(found, Event{Time: time.UnixMicro(boot.First), Kind: Boot, Type: Started, Title: "Komputer włączony", Source: "journald"})
		}
	}
	found = append(found, packages("/var/log/pacman.log", parsePacman)...)
	found = append(found, packages("/var/log/dpkg.log", parseDpkg)...)
	return found, failure
}

type journalLine map[string]any

func journal(output []byte) []journalLine {
	var lines []journalLine
	scanner := bufio.NewScanner(bytes.NewReader(output))
	scanner.Buffer(nil, 1<<22)
	for scanner.Scan() {
		var line journalLine
		if json.Unmarshal(scanner.Bytes(), &line) == nil {
			lines = append(lines, line)
		}
	}
	return lines
}

func (l journalLine) text(name string) string {
	value, _ := l[name].(string)
	return value
}

func (l journalLine) fields(names ...string) []Field {
	var fields []Field
	for _, name := range names {
		if text := l.text(name); text != "" {
			fields = append(fields, Field{name, text})
		}
	}
	return fields
}

func (l journalLine) time() time.Time {
	microseconds, _ := strconv.ParseInt(l.text("__REALTIME_TIMESTAMP"), 10, 64)
	return time.UnixMicro(microseconds)
}

func parseKernel(output []byte) []Event {
	var found []Event
	for _, line := range journal(output) {
		for _, known := range kernelPatterns {
			match := known.pattern.FindStringSubmatch(line.text("MESSAGE"))
			if match == nil {
				continue
			}
			event := Event{
				Time: line.time(), Kind: known.kind, Type: known.exact, Title: known.title, Detail: match[1],
				Source: "jądro systemu", Raw: line.fields("MESSAGE"),
			}
			if strings.HasSuffix(known.title, ": ") {
				event.Title, event.Detail, event.Program = known.title+match[1], "", match[1]
			}
			found = append(found, event)
			break
		}
	}
	return found
}

// packages czyta dziennik pakietów razem z poprzednim, już odłożonym plikiem.
func packages(path string, parse func(line string) (Event, bool)) []Event {
	paths, _ := filepath.Glob(path + ".1")
	var found []Event
	for _, path := range append(paths, path) {
		content, _ := os.ReadFile(path)
		for line := range strings.Lines(string(content)) {
			if event, known := parse(strings.TrimSpace(line)); known {
				found = append(found, event)
			}
		}
	}
	return found
}

var (
	pacmanPattern = regexp.MustCompile(`^\[(.+?)\] \[ALPM\] (installed|upgraded|downgraded|removed) (\S+) \((.+)\)$`)
	dpkgPattern   = regexp.MustCompile(`^(\S+ \S+) (install|upgrade|remove) ([^: ]+)\S* (\S+) (\S+)$`)
	verbs         = map[string]string{
		"installed": "Zainstalowany", "upgraded": "Zaktualizowany", "downgraded": "Cofnięty", "removed": "Usunięty",
		"install": "Zainstalowany", "upgrade": "Zaktualizowany", "remove": "Usunięty",
	}
)

func parsePacman(line string) (Event, bool) {
	match := pacmanPattern.FindStringSubmatch(line)
	if match == nil {
		return Event{}, false
	}
	at, err := time.Parse("2006-01-02T15:04:05-0700", match[1])
	return Event{Time: at, Kind: Update, Type: Updated, Source: "pacman.log", Title: verbs[match[2]] + ": " + match[3], Detail: strings.ReplaceAll(match[4], " -> ", " → ")}, err == nil
}

func parseDpkg(line string) (Event, bool) {
	match := dpkgPattern.FindStringSubmatch(line)
	if match == nil {
		return Event{}, false
	}
	at, err := time.ParseInLocation("2006-01-02 15:04:05", match[1], time.Local)
	detail := match[4] + " → " + match[5]
	if match[4] == "<none>" {
		detail = match[5]
	} else if match[2] == "remove" {
		detail = match[4]
	}
	return Event{Time: at, Kind: Update, Type: Updated, Source: "dpkg.log", Title: verbs[match[2]] + ": " + match[3], Detail: detail}, err == nil
}
