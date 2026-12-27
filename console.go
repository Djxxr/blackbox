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

  blackbox                    opens the window and starts recording if needed
  blackbox issues [PERIOD]    crashes, errors and freezes with explanations
  blackbox changes [PERIOD]   what changed in the system
  blackbox slow [PERIOD]      when the computer was overloaded and by what
  blackbox why                why the computer is slow right now
  blackbox sensors            latest temperatures, voltages and fans
  blackbox log [PERIOD]       Event Log warnings and errors in plain words
  blackbox scan               takes a system snapshot now
  blackbox test [FILE]        checks what works on this computer
  blackbox stop               stops recording
  blackbox menu               adds the program to the menu (Linux)
  blackbox install            installs the program, --quiet without questions
  blackbox uninstall          removes the program and services, --data also recordings

PERIOD is for example 12h, 7d or a date like 2026-12-20. Without it: the last day.`

// out to the terminal, but in the chosen language.
var out = language.Through(os.Stdout)

var reasons = map[slow.Reason]string{
	slow.CPU: "CPU", slow.Memory: "RAM", slow.Disk: "disk", slow.Lag: "freeze",
}

var (
	units = map[sensors.Kind]string{
		sensors.Temperature: "°C", sensors.Voltage: "V", sensors.Fan: "RPM", sensors.Speed: "%", sensors.Power: "W", sensors.Clock: "MHz", sensors.Level: "%",
	}
	worries = map[eventlog.Worry]string{eventlog.Act: "[important]", eventlog.Watch: "[check]", eventlog.Ignore: "[ignore]", eventlog.Unknown: "[unknown]"}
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
			fmt.Fprintln(out, "Added:", path)
		}
		return err
	case "stop":
		running, err := connect(directory)
		if err != nil {
			fmt.Fprintln(out, "Blackbox isn't running.")
			return nil
		}
		return running.stop(filepath.Join(directory, instanceFile))
	case "issues", "changes", "slow", "scan", "why", "sensors", "log", "test":
	default:
		return fmt.Errorf("unknown command “%s”\n\n%s", command, help)
	}

	choices, err := settings.Open(directory)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Settings:", err)
	}
	opened, err := box.Open(directory, choices)
	if err != nil {
		return err
	}
	if command == "scan" {
		if _, err := connect(directory); err == nil {
			return fmt.Errorf("Blackbox is running and takes a snapshot every 15 minutes by itself")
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
	return now, fmt.Errorf("can't read the period “%s”, use for example 12h, 7d or 2026-12-20", text)
}

func printChanges(opened *box.Box, from time.Time) error {
	comparison, err := opened.Compare(from, time.Now())
	if err != nil {
		return err
	}
	if comparison.First.IsZero() {
		fmt.Fprintln(out, "There is no snapshot yet.")
	} else if comparison.First.After(from) {
		fmt.Fprintln(out, "The first snapshot is only from", moment(comparison.First))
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
		fmt.Fprintln(out, "Blackbox found no problems in this period.")
	}
	for _, issue := range diagnosis.Issues {
		fmt.Fprintf(out, "%s\n  times: %d, most recently %s\n", issue.Title, issue.Count, moment(time.UnixMilli(issue.Times[0])))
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
		fmt.Fprintln(out, "Nothing overloaded the computer in this period.")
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
		fmt.Fprintln(out, "No readings from the last 2 minutes. Check that Blackbox is running and that sensors are turned on.")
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
		fmt.Fprintf(out, "%s %s\n  %s, times: %d, most recently %s\n", worries[group.Worry], title, source, group.Count, moment(time.UnixMilli(group.Last)))
	}
	if cut {
		fmt.Fprintln(out, "There are more entries. Use a shorter period to see all of them.")
	}
	return nil
}

func moment(at time.Time) string { return at.Local().Format("2006-01-02 15:04:05") }
