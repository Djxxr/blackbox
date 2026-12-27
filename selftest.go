package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"blackbox/internal/box"
	"blackbox/internal/disks"
	"blackbox/internal/helper"
	"blackbox/internal/language"
	"blackbox/internal/maintain"
	"blackbox/internal/meter"
	"blackbox/internal/network"
	"blackbox/internal/optimize"
	"blackbox/internal/stress"
	"blackbox/internal/tune"
)

// probe to jedno sprawdzenie. Każde tylko czyta, więc komendę można uruchomić zawsze i wszędzie.
type probe struct {
	name string
	run  func() (string, error)
}

// selfTest uruchamia na tym komputerze wszystko, co Blackbox czyta, i mówi, co działa.
// Raport nie zawiera nazw plików ani programów użytkownika, tylko liczby i ustawienia.
func selfTest(directory string, opened *box.Box, arguments []string) error {
	output := io.Writer(os.Stdout)
	if len(arguments) > 0 {
		file, err := os.Create(arguments[0])
		if err != nil {
			return err
		}
		defer file.Close()
		output = file
	}
	fmt.Fprintf(output, "Blackbox %s, %s/%s\r\n\r\n", version, runtime.GOOS, runtime.GOARCH)
	bad := 0
	for _, one := range probes(directory, opened) {
		started := time.Now()
		answer, err := safely(one.run)
		mark := "OK "
		if err != nil {
			mark, answer = "ZLE", err.Error()
			bad++
		}
		fmt.Fprintf(output, "%s %-12s %6d ms  %s\r\n", mark, language.T(one.name), time.Since(started).Milliseconds(), strings.ReplaceAll(language.Lines(answer), "\n", "\r\n                             "))
	}
	fmt.Fprintf(output, "\r\n%s: %d\r\n", language.T("Problemy"), bad)
	return nil
}

func safely(run func() (string, error)) (answer string, err error) {
	defer func() {
		if reason := recover(); reason != nil {
			err = fmt.Errorf("wywrócił się: %v", reason)
		}
	}()
	return run()
}

func probes(directory string, opened *box.Box) []probe {
	now := time.Now()
	return []probe{
		{"instancja", func() (string, error) {
			running, err := connect(directory)
			return "działa " + running.Build, err
		}},
		{"dyski", func() (string, error) {
			found, err := disks.Read()
			lines := []string{fmt.Sprintf("%d", len(found))}
			for _, disk := range found {
				line := fmt.Sprintf("%s %s %d GB", disk.Name, disk.Kind, disk.Size/1e9)
				if disk.Spare != nil && disk.Wear != nil {
					line += fmt.Sprintf(", zużycie %d%%, zapas %d%%, %d h, zapisane %.1f TB, błędy %d, nagłe wyłączenia %d, ostrzeżenia %#x", *disk.Wear, *disk.Spare, *disk.Hours, *disk.Written, *disk.Errors, *disk.Unsafe, disk.Critical)
				}
				if disk.Spare == nil && disk.Hours != nil {
					line += fmt.Sprintf(", %d h", *disk.Hours)
				}
				if disk.Temperature != nil {
					line += fmt.Sprintf(", %d°C", *disk.Temperature)
				}
				lines = append(lines, line)
			}
			if err != nil {
				lines = append(lines, "uwaga: "+err.Error())
			}
			return strings.Join(lines, "\n"), nil
		}},
		{"czujniki", func() (string, error) {
			tracks, err := opened.Tracks(now.Add(-2*time.Minute).UnixMilli(), now.UnixMilli())
			lines := []string{fmt.Sprintf("%d odczytów", len(tracks))}
			for _, track := range tracks {
				lines = append(lines, fmt.Sprintf("%s | %s | %.5g %s", track.Device, track.Name, track.Value, units[track.Kind]))
			}
			return strings.Join(lines, "\n"), err
		}},
		{"usługa", func() (string, error) {
			state := (&helper.Manager{Version: version}).State()
			return fmt.Sprintf("%+v", state), nil
		}},
		{"dyski", func() (string, error) { return fmt.Sprintf("%+v", meter.Volumes()), nil }},
		{"programy", func() (string, error) {
			groups, err := meter.NewWatch().Groups()
			return fmt.Sprintf("%d programów", len(groups)), err
		}},
		{"tuning", func() (string, error) {
			var lines []string
			for _, item := range tune.Items() {
				lines = append(lines, fmt.Sprintf("%s = %s (%s)", item.ID, item.Current, item.Suggested))
			}
			return fmt.Sprintf("%d ustawień\n", len(lines)) + strings.Join(lines, "\n"), nil
		}},
		{"fakty", func() (string, error) { return fmt.Sprintf("%+v", tune.Gather()), nil }},
		{"check", func() (string, error) {
			findings, err := opened.Check()
			var lines []string
			for _, finding := range findings {
				lines = append(lines, string(finding.Tone)+": "+finding.ID)
			}
			return strings.Join(lines, ", "), err
		}},
		{"issues", func() (string, error) {
			diagnosis, err := opened.Diagnose(now.AddDate(0, 0, -30), now)
			var lines []string
			for _, issue := range diagnosis.Issues {
				lines = append(lines, fmt.Sprintf("%s x%d", issue.Title, issue.Count))
			}
			return strings.Join(lines, "\n"), err
		}},
		{"slowdown", func() (string, error) {
			verdict, err := opened.Slowdown()
			return verdict.Title, err
		}},
		{"startup", func() (string, error) { return fmt.Sprintf("%d pozycji", len(optimize.Startup())), nil }},
		{"cleanup", func() (string, error) { return fmt.Sprintf("%d miejsc", len(optimize.Cleanups())), nil }},
		{"sieć", func() (string, error) { return network.Describe(), nil }},
		{"połączenia", func() (string, error) {
			connections, err := opened.Connections()
			return fmt.Sprintf("porty %d z %d, programów %d", connections.Used, connections.Limit, len(connections.Programs)), err
		}},
		{"maintenance", func() (string, error) { return fmt.Sprintf("%d zadań", len(maintain.Jobs())), nil }},
		{"stability", func() (string, error) {
			total, free := stress.Memory()
			return fmt.Sprintf("RAM %d MB, wolne %d MB, start komputera %s", total, free, moment(stress.Booted())), stress.Check()
		}},
		{"deep", func() (string, error) {
			report := opened.Deep()
			if report == nil {
				return "jeszcze nie uruchamiany", nil
			}
			return fmt.Sprintf("dysków %d, dumpów %d", len(report.Disks), len(report.Dumps)), nil
		}},
	}
}
