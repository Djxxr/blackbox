// Blackbox remembers what was happening with the computer and helps to find out why something went wrong.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"blackbox/internal/apps"
	"blackbox/internal/boost"
	"blackbox/internal/box"
	"blackbox/internal/cooling"
	"blackbox/internal/drivers"
	"blackbox/internal/frames"
	"blackbox/internal/helper"
	"blackbox/internal/language"
	"blackbox/internal/maintain"
	"blackbox/internal/process"
	"blackbox/internal/run"
	"blackbox/internal/sensors"
	"blackbox/internal/settings"
	"blackbox/internal/setup"
	"blackbox/internal/shell"
	"blackbox/internal/stress"
	"blackbox/internal/trace"
	"blackbox/internal/tune"
	"blackbox/internal/update"
	"blackbox/internal/watch"
	"blackbox/internal/web"
)

var version = "1.7.0" // a variable, so that a test can build two versions

const (
	instanceFile = "instance.json"
	logFile      = "log.txt"
	maxLog       = 1 << 20
	// The installed program starts itself with this after an update: only recording, because the window is already open.
	continueCommand = "continue"
	startLimit      = 25 * time.Second // the start may wait until the previous version closes
)

//go:embed assets/icon.svg
var icon []byte

// instance is the calling card of a running Blackbox. Only its user can read the file.
type instance struct {
	Port   int    `json:"port"`
	Secret string `json:"secret"`
	Build  string `json:"build"`
}

func main() {
	shell.Harden()
	setup.Icon = icon
	language.Use("en") // until the settings are read
	arguments := os.Args[1:]
	command := ""
	if len(arguments) > 0 {
		command, arguments = arguments[0], arguments[1:]
	}
	if privileged, err := elevated(command, arguments); privileged {
		if err != nil {
			os.Exit(1)
		}
		return
	}
	if command == "install" || command == "uninstall" {
		if err := installer(command, arguments); err != nil {
			fmt.Fprintln(language.Through(os.Stderr), err)
			os.Exit(1)
		}
		return
	}
	directory, err := shell.Directory()
	if err == nil {
		err = os.MkdirAll(directory, 0o700)
	}
	if err == nil {
		switch command {
		case "":
			err = open(directory)
		case continueCommand:
			_, err = background(directory)
		case "run":
			err = record(directory)
		default:
			shell.AttachConsole()
			err = console(directory, command, arguments)
		}
	}
	if err != nil {
		fmt.Fprintln(language.Through(os.Stderr), err)
		os.Exit(1)
	}
}

// elevated runs the commands of helper processes, mainly those with administrator rights. They don't touch the user's folder.
func elevated(command string, arguments []string) (bool, error) {
	if command == "deep" || setup.Known(command) || command == trace.Command || command == frames.Command || command == maintain.Command || command == tune.Command || helper.Known(command) || cooling.Known(command) || watch.Known(command) || command == drivers.Command {
		shell.CleanEnvironment()
	}
	switch {
	case command == "deep":
		return true, deepScan(arguments)
	case command == maintain.Command:
		return true, maintenance(arguments)
	case setup.Known(command):
		return true, setupAsAdmin(command, arguments)
	case command == frames.Command:
		return true, web.RunFrames(arguments)
	case command == trace.Command:
		return true, traceFreeze(arguments)
	case command == apps.Command: // installers need the ordinary environment of the account, so it stays
		return true, appsAsAdmin(arguments)
	case command == cooling.CommandService:
		return true, cooling.Serve(version)
	case command == cooling.CommandGuard:
		return true, cooling.Guard()
	case cooling.Known(command):
		return true, cooling.Command(command, arguments)
	case command == tune.Command:
		return true, tuneAsAdmin(arguments)
	case command == stress.Command: // a standard account, only in a separate process
		return true, stress.Work(arguments, os.Stdin, os.Stdout)
	case command == drivers.Command:
		return true, driverBack(arguments)
	case command == watch.CommandService:
		return true, watch.Serve(version)
	case watch.Known(command):
		return true, watch.Command(command)
	case command == helper.CommandService:
		return true, helper.Serve(version)
	case helper.Known(command):
		return true, helper.Command(command)
	}
	return false, nil
}

// open shows the window, and if Blackbox isn't running yet, starts it first.
func open(directory string) error {
	installed := setup.Now()
	if !installed.Here && update.Newer(installed.Version, version) { // an old file can't push out a newer, installed version
		return startInstalled("")
	}
	running, err := background(directory)
	if err != nil {
		return err
	}
	var answer struct{ Ticket string }
	if err := running.call("ticket", &answer); err != nil {
		return err
	}
	return shell.OpenWindow(windowAddress(running.Port, answer.Ticket), directory)
}

// background makes sure that exactly this program is recording, and returns the way to reach it.
func background(directory string) (instance, error) {
	if setup.Now().Here { // autostart may still have pointed to the file from before installing
		shell.MoveAutostart()
	}
	running, err := connect(directory)
	outdated := err == nil && running.Build != build()
	if err == nil && !outdated {
		return running, nil
	}
	if outdated { // another version of the program is running in the background, so this one replaces it
		if err := running.stop(filepath.Join(directory, instanceFile)); err != nil {
			return running, err
		}
	}
	program, err := os.Executable()
	if err != nil {
		return running, err
	}
	process := exec.Command(program, "run")
	shell.Detach(process)
	if err := process.Start(); err != nil {
		return running, err
	}
	for deadline := time.Now().Add(startLimit); ; time.Sleep(100 * time.Millisecond) {
		if running, err = connect(directory); err == nil {
			return running, nil
		}
		if time.Now().After(deadline) {
			return running, fmt.Errorf("Blackbox didn't start, details are in %s", filepath.Join(directory, logFile))
		}
	}
}

// record records in the background until the program ends.
func record(directory string) error {
	if _, err := connect(directory); err == nil {
		return errors.New("Blackbox is already running")
	}
	adopt(directory)
	defer writeLogTo(filepath.Join(directory, logFile))()
	choices, err := settings.Open(directory)
	if err != nil {
		log.Printf("Settings go back to defaults: %v", err)
	}
	opened, err := box.Open(directory, choices)
	if err != nil {
		log.Print(err)
		return err
	}
	tuning, err := tune.Open(directory, shell.Elevate)
	if err != nil {
		log.Printf("The change history starts over: %v", err)
	}
	opened.Boost, err = boost.Open(directory, boost.System{
		Plan: tune.ActivePlan, SetPlan: tune.SetPlan, Fast: tune.FastPlan(),
		Quiet: process.Quiet, Normal: process.Normal, Protected: process.Protected,
	})
	if err != nil {
		log.Printf("Game boost starts over: %v", err)
	}
	opened.Stress, err = stress.Open(directory, stress.System{
		Launch: work, Memory: stress.Memory, Booted: stress.Booted, Hurry: opened.Hurry, Hardware: opened.HardwareErrors, Finished: opened.Tested,
		Sensors: func() ([]sensors.Reading, time.Time) {
			readings, _, at := opened.Sensors()
			return readings, at
		},
	})
	if err != nil {
		log.Printf("Stability test results start over: %v", err)
	}
	opened.Cooling = &cooling.Follower{}
	opened.Watch = &watch.Manager{Version: version, Directory: directory, Elevate: shell.Elevate, Declined: shell.ErrDeclined}
	opened.Watch.Follow(choices.Get().Freezes)
	var server *web.Server
	show := func(place string) {
		address := web.Place(windowAddress(server.Port, server.Ticket()), place)
		if err := shell.OpenWindow(address, directory); err != nil {
			log.Print(err)
		}
	}
	opened.Notify = func(alert box.Alert) { shell.Notify(alert.Title, alert.Text, func() { show(alert.Place) }) }
	stop, stopped := make(chan struct{}), make(chan struct{})
	path := filepath.Join(directory, instanceFile)
	quit := sync.OnceFunc(func() {
		opened.Boost.Stop()
		opened.Stress.Stop()
		opened.Watch.Follow(false)
		server.Close()
		close(stop)
		select {
		case <-stopped:
		case <-time.After(3 * time.Second): // a snapshot in progress can't hold up shutting the system down
		}
		os.Remove(path)
		log.Print("Recording ended")
		os.Exit(0)
	})
	server, err = web.Listen(opened, web.Desk{
		Version: version, Directory: directory, Settings: choices, Stop: quit,
		Autostart: shell.Autostart, SetAutostart: shell.SetAutostart, StartupSettings: shell.OpenStartupSettings,
		Elevate: shell.Elevate, ElevateAndWait: shell.ElevateAndWait, OpenPath: shell.OpenPath, OpenDriverSite: shell.OpenDriverSite, OpenApps: shell.OpenApps, OpenWeb: shell.OpenWeb,
		StartInstalled: func() error { return startInstalled(continueCommand) },
		Sensors:        &helper.Manager{Version: version, Elevate: shell.Elevate, Declined: shell.ErrDeclined},
		Cooling:        &cooling.Manager{Version: version, Elevate: shell.Elevate, Declined: shell.ErrDeclined, DriverReady: helper.DriverReady, DriverInstall: helper.InstallDriver},
		Tuning:         tuning, Boost: opened.Boost, Stress: opened.Stress, OpenScreen: shell.OpenScreen,
	})
	if err != nil {
		log.Print(err)
		return err
	}
	card, _ := json.Marshal(instance{server.Port, server.Secret, build()})
	if err := os.WriteFile(path, card, 0o600); err != nil {
		log.Print(err)
		return err
	}
	log.Print("Recording started, version ", version)
	go func() { log.Print(server.Serve()) }()
	go server.Resume()
	go server.FollowUpdates(stop)
	go func() { opened.Record(stop); close(stopped) }()
	shell.Run(shell.Tray{
		Open: func() { show("") },
		Quit: quit, Autostart: shell.Autostart, SetAutostart: shell.SetAutostart,
	})
	quit()
	return nil
}

// work prepares a separate process that loads the computer during a stability test.
func work(kind string, megabytes, seconds int) *exec.Cmd {
	program, err := os.Executable()
	if err != nil {
		program = os.Args[0]
	}
	return run.Hidden(context.Background(), program, stress.Command, kind, strconv.Itoa(megabytes), strconv.Itoa(seconds))
}

// deepScan reads the sources that need an administrator and hands them to the running Blackbox.
func deepScan(arguments []string) error {
	if len(arguments) != 3 {
		return errors.New("Blackbox runs this command by itself")
	}
	port, err := strconv.Atoi(arguments[0])
	if err != nil {
		return err
	}
	return web.SendDeep(port, arguments[1], strings.Split(arguments[2], ","))
}

// maintenance does one task from a closed list.
func maintenance(arguments []string) error {
	if len(arguments) != 3 {
		return errors.New("Blackbox runs this command by itself")
	}
	port, err := strconv.Atoi(arguments[0])
	if err != nil {
		return err
	}
	return web.RunMaintenance(port, arguments[1], arguments[2])
}

// traceFreeze listens to kernel events for a few minutes.
func traceFreeze(arguments []string) error {
	if len(arguments) != 3 {
		return errors.New("Blackbox runs this command by itself")
	}
	port, err := strconv.Atoi(arguments[0])
	if err != nil {
		return err
	}
	minutes, err := strconv.Atoi(arguments[2])
	if err != nil {
		return err
	}
	return web.RunTrace(port, arguments[1], minutes)
}

// driverBack goes back to the previous driver of one device.
func driverBack(arguments []string) error {
	if len(arguments) != 3 {
		return errors.New("Blackbox runs this command by itself")
	}
	port, err := strconv.Atoi(arguments[0])
	if err != nil {
		return err
	}
	return web.RunRollback(port, arguments[1], arguments[2])
}

// appsAsAdmin installs or removes the chosen programs with one approval.
func appsAsAdmin(arguments []string) error {
	if len(arguments) < 4 {
		return errors.New("Blackbox runs this command by itself")
	}
	port, err := strconv.Atoi(arguments[0])
	if err != nil {
		return err
	}
	return web.RunApps(port, arguments[1], arguments[2], arguments[3:])
}

// tuneAsAdmin saves settings from a closed list that a standard account has no rights to.
func tuneAsAdmin(arguments []string) error {
	var changes []tune.Change
	for _, argument := range arguments {
		change, err := tune.Parse(argument)
		if err != nil {
			return err
		}
		changes = append(changes, change)
	}
	return tune.Write(changes, true)
}

// build tells builds apart, also those with the same version number.
func build() string {
	program, err := os.Executable()
	if err != nil {
		return version
	}
	info, err := os.Stat(program)
	if err != nil {
		return version
	}
	return fmt.Sprintf("%s-%d-%d", version, info.Size(), info.ModTime().Unix())
}

// stop ends recording and waits until the program really closes.
func (i instance) stop(card string) error {
	var done bool
	if err := i.call("stop", &done); err != nil {
		return err
	}
	for deadline := time.Now().Add(startLimit); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(card); err != nil {
			return nil
		}
		if err := i.call("ticket", nil); err != nil {
			return nil
		}
	}
	return errors.New("the running version won't close")
}

func windowAddress(port int, ticket string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/enter?ticket=%s", port, ticket)
}

func connect(directory string) (instance, error) {
	var running instance
	content, err := os.ReadFile(filepath.Join(directory, instanceFile))
	if err != nil {
		return running, err
	}
	if err := json.Unmarshal(content, &running); err != nil {
		return running, err
	}
	var answer struct{ Ticket string }
	return running, running.call("ticket", &answer)
}

func (i instance) call(action string, answer any) error {
	request, err := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/cli/%s", i.Port, action), nil)
	if err != nil {
		return err
	}
	request.Header.Set("X-Blackbox", i.Secret)
	request.Header.Set("X-Skrzynka", i.Secret) // the header was called this up to version 0.3
	client := http.Client{Timeout: 3 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Blackbox responded: %s", response.Status)
	}
	if answer == nil {
		return nil
	}
	return json.NewDecoder(response.Body).Decode(answer)
}

func writeLogTo(path string) func() {
	if info, err := os.Stat(path); err == nil && info.Size() > maxLog {
		os.Rename(path, path+".stary")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return func() {}
	}
	log.SetOutput(file)
	return func() { file.Close() }
}
