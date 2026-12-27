package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"blackbox/internal/box"
	"blackbox/internal/diagnose"
	"blackbox/internal/eventlog"
	"blackbox/internal/inventory"
	"blackbox/internal/language"
	"blackbox/internal/sensors"
	"blackbox/internal/settings"
	"blackbox/internal/shell"
	"blackbox/internal/slow"
)

const help = `Blackbox ` + version + `

  blackbox                   otwiera okno, a w razie potrzeby zaczyna nagrywać
  blackbox issues [OKRES]    crashe, błędy i freeze z wyjaśnieniem
  blackbox changes [OKRES]   co się zmieniło w systemie
  blackbox slow [OKRES]      kiedy komputer był przeciążony i czym
  blackbox why               czemu komputer muli teraz
  blackbox sensors           temperatury, napięcia i wentylatory z ostatniej chwili
  blackbox log [OKRES]       ostrzeżenia i błędy z Event Logu, prostym językiem
  blackbox scan              robi snapshot systemu teraz
  blackbox test [PLIK]       sprawdza, co z tego wszystkiego działa na tym komputerze
  blackbox stop              kończy nagrywanie
  blackbox menu              dodaje program do menu (Linux)
  blackbox install           instaluje program w systemie, --quiet bez pytań
  blackbox uninstall         usuwa program i usługi, --data także nagrania

OKRES to na przykład 12h, 7d albo data 2026-12-20. Bez niego: ostatnia doba.`

// out to terminal, ale w wybranym języku.
var out = language.Through(os.Stdout)

var reasons = map[slow.Reason]string{
	slow.CPU: "CPU", slow.Memory: "RAM", slow.Disk: "dysk", slow.Lag: "freeze",
}

var (
	units = map[sensors.Kind]string{
		sensors.Temperature: "°C", sensors.Voltage: "V", sensors.Fan: "RPM", sensors.Speed: "%", sensors.Power: "W", sensors.Clock: "MHz", sensors.Level: "%",
	}
	worries = map[eventlog.Worry]string{eventlog.Act: "[ważne]", eventlog.Watch: "[sprawdź]", eventlog.Ignore: "[pomiń]", eventlog.Unknown: "[nieznane]"}
)

func console(directory, command string, arguments []string) error {
	switch command {
	case "help", "--help", "-h":
		fmt.Fprintln(out, help)
		return nil
	case "version", "--version":
		fmt.Fprintln(out, version)
		return nil
	case "menu":
		path, err := shell.AddToMenu(icon)
		if err == nil {
			fmt.Fprintln(out, "Dodane:", path)
		}
		return err
	case "stop":
		running, err := connect(directory)
		if err != nil {
			fmt.Fprintln(out, "Blackbox nie działa.")
			return nil
		}
		return running.stop(filepath.Join(directory, instanceFile))
	case "issues", "changes", "slow", "scan", "why", "sensors", "log", "test":
	default:
		return fmt.Errorf("nie znam komendy „%s”\n\n%s", command, help)
	}

	choices, err := settings.Open(directory)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Ustawienia:", err)
	}
	opened, err := box.Open(directory, choices)
	if err != nil {
		return err
	}
	if command == "scan" {
		if _, err := connect(directory); err == nil {
			return fmt.Errorf("Blackbox działa i sam robi snapshot co kwadrans")
		}
		return opened.TakeInventory()
	}
	switch command {
	case "why":
		return printWhy(opened)
	case "sensors":
		return printSensors(opened)
	case "test":
		return selfTest(directory, opened, arguments)
	}
	from, err := since(arguments, time.Now())
	if err != nil {
		return err
	}
	switch command {
	case "issues":
		return printIssues(opened, from)
	case "changes":
		return printChanges(opened, from)
	case "log":
		return printLog(from)
	}
	return printSlow(opened, from)
}

func since(arguments []string, now time.Time) (time.Time, error) {
	if len(arguments) == 0 {
		return now.AddDate(0, 0, -1), nil
	}
	text := arguments[0]
	if day, err := time.ParseInLocation("2006-01-02", text, now.Location()); err == nil {
		return day, nil
	}
	if days, found := strings.CutSuffix(text, "d"); found {
		if count, err := strconv.Atoi(days); err == nil && count > 0 {
			return now.AddDate(0, 0, -count), nil
		}
	}
	if duration, err := time.ParseDuration(text); err == nil && duration > 0 {
		return now.Add(-duration), nil
	}
	return now, fmt.Errorf("nie rozumiem okresu „%s”, podaj na przykład 12h, 7d albo 2026-12-20", text)
}

func printChanges(opened *box.Box, from time.Time) error {
	comparison, err := opened.Compare(from, time.Now())
	if err != nil {
		return err
	}
	if comparison.First.IsZero() {
		fmt.Fprintln(out, "Nie ma jeszcze żadnego snapshotu.")
	} else if comparison.First.After(from) {
		fmt.Fprintln(out, "Pierwszy snapshot jest dopiero z", moment(comparison.First))
	}
	titles := map[inventory.Category]string{}
	for _, category := range inventory.Categories {
		titles[category.ID] = category.Title
	}
	signs := map[string]string{"added": "+", "removed": "-", "changed": "~"}
	table := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	for _, change := range comparison.Changes {
		detail := change.Before + change.After
		if change.Kind == "changed" {
			detail = change.Before + " → " + change.After
		}
		fmt.Fprintf(language.Through(table), "%s\t%s\t%s\t%s\n", signs[change.Kind], titles[change.Category], change.Name, detail)
	}
	for _, mark := range comparison.Marks {
		fmt.Fprintf(language.Through(table), "!\t%s\t%s\t%s\n", moment(time.UnixMilli(mark.Time)), mark.Title, mark.Detail)
	}
	return table.Flush()
}

func printIssues(opened *box.Box, from time.Time) error {
	diagnosis, err := opened.Diagnose(from, time.Now())
	if err != nil {
		return err
	}
	if len(diagnosis.Issues) == 0 {
		fmt.Fprintln(out, "W tym czasie Blackbox nie znalazł problemów.")
	}
	for _, issue := range diagnosis.Issues {
		fmt.Fprintf(out, "%s\n  razy: %d, ostatnio %s\n", issue.Title, issue.Count, moment(time.UnixMilli(issue.Times[0])))
		for _, cause := range issue.Causes {
			fmt.Fprintf(out, "  %s: %s. %s\n", diagnose.Strengths[cause.Strength], cause.Text, cause.Why)
		}
		fmt.Fprintln(out)
	}
	return nil
}

func printSlow(opened *box.Box, from time.Time) error {
	tape, err := opened.Tape(from.UnixMilli(), time.Now().UnixMilli(), 1)
	if err != nil {
		return err
	}
	if len(tape.Episodes) == 0 {
		fmt.Fprintln(out, "W tym czasie nic nie przeciążało komputera.")
	}
	table := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	for _, episode := range tape.Episodes {
		length := time.Duration(episode.To-episode.From) * time.Millisecond
		fmt.Fprintf(language.Through(table), "%s\t%s\t%s\t%s\n", moment(time.UnixMilli(episode.From)), length.Round(time.Second), reasons[episode.Reason], episode.Culprit)
	}
	return table.Flush()
}

func printWhy(opened *box.Box) error {
	verdict, err := opened.Slowdown()
	if err != nil {
		return err
	}
	fmt.Fprintln(out, verdict.Title)
	fmt.Fprintln(out, verdict.Meaning)
	table := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table)
	for _, check := range verdict.Checks {
		sign := " "
		if check.Full {
			sign = "!"
		}
		fmt.Fprintf(language.Through(table), "%s %s\t%s\t%s\n", sign, check.Title, check.Value, check.Note)
	}
	table.Flush()
	for _, cause := range verdict.Causes {
		fmt.Fprintf(out, "\n%s: %s. %s\n", diagnose.Strengths[cause.Strength], cause.Text, cause.Why)
	}
	return nil
}

func printSensors(opened *box.Box) error {
	now := time.Now()
	tracks, err := opened.Tracks(now.Add(-2*time.Minute).UnixMilli(), now.UnixMilli())
	if err != nil {
		return err
	}
	if len(tracks) == 0 {
		fmt.Fprintln(out, "Brak odczytów z ostatnich 2 minut. Sprawdź, czy Blackbox działa i czy czujniki są włączone.")
		return nil
	}
	table := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	for _, track := range tracks {
		fmt.Fprintf(language.Through(table), "%s\t%s\t%.5g %s\n", track.Device, track.Name, track.Value, units[track.Kind])
	}
	return table.Flush()
}

func printLog(from time.Time) error {
	groups, cut, err := eventlog.Read(from)
	if err != nil {
		return err
	}
	for _, group := range groups {
		title := group.Title
		if title == "" {
			title, _, _ = strings.Cut(group.Message, "\n")
		}
		source := group.Source
		if group.ID != 0 {
			source += " " + strconv.Itoa(group.ID)
		}
		fmt.Fprintf(out, "%s %s\n  %s, razy: %d, ostatnio %s\n", worries[group.Worry], title, source, group.Count, moment(time.UnixMilli(group.Last)))
	}
	if cut {
		fmt.Fprintln(out, "Wpisów jest więcej. Podaj krótszy okres, żeby zobaczyć wszystkie.")
	}
	return nil
}

func moment(at time.Time) string { return at.Local().Format("2006-01-02 15:04:05") }
