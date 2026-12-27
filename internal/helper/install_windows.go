package helper

import (
	"errors"
	"runtime"

	"blackbox/internal/pawn"
	"blackbox/internal/run"
	"blackbox/internal/sensors"
	"blackbox/internal/service"
)

const (
	failureValue = "Failure"
	guardValue   = "Reading" // set when the service began reading and the first minute hasn't passed yet
)

var definition = service.Definition{
	Name: "BlackboxSensors", Title: "Blackbox Sensors", Program: "blackbox-sensors.exe", Command: CommandService, Key: `SOFTWARE\Blackbox`, Delayed: true,
	Note: "Reads temperatures, voltages, fans and disk health, and passes them to Blackbox. It changes nothing.",
}

func driverVersion() string { return pawn.Version() }

func current(version string) State {
	state := State{Supported: runtime.GOARCH == "amd64", Driver: driverVersion(), Service: Status(definition.Status())}
	if shared, ok := sensors.ReadShared(); ok && state.Service == Running {
		state.Chip, state.Board, state.Readings, state.Problem = shared.Chip, shared.Board, len(shared.Readings), shared.Problem
		state.Outdated = shared.Version != version
	}
	return state
}

// InstallDriver leaves the installation to the Windows package manager. Winget downloads the official installer
// and checks its checksum, and a person gives the administrator's approval in the system prompt.
func InstallDriver() error {
	output, err := run.Within(installLimit, "winget.exe", "install", "--id", "namazso.PawnIO", "--exact", "--source", "winget",
		"--silent", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity")
	if driverVersion() != "" {
		return nil
	}
	if err != nil && len(output) == 0 {
		return errors.New("winget isn't available here. Download the driver from pawnio.eu, install it and click again")
	}
	return errors.New("the PawnIO installation didn't finish. Try again or install it from pawnio.eu")
}

func lastFailure() string { return definition.Remembered(failureValue) }

// Known says whether this is a command for a process with administrator rights.
func Known(name string) bool {
	return name == CommandInstall || name == CommandRemove || name == CommandRetry
}

// Command does one thing as administrator. The reason for a failure stays in the registry,
// where a standard process can read it.
func Command(name string) error {
	definition.Forget(failureValue)
	var err error
	switch name {
	case CommandInstall:
		definition.Forget(guardValue)
		err = definition.Install()
	case CommandRemove:
		err = definition.Remove()
	case CommandRetry:
		definition.Forget(guardValue)
		if err = definition.Stop(); err == nil {
			err = definition.Start()
		}
	}
	if err != nil {
		definition.Remember(failureValue, err.Error())
	}
	return err
}

// DriverReady says whether the hardware driver is there.
func DriverReady() bool { return driverVersion() != "" }
