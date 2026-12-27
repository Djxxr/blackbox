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
	guardValue   = "Reading" // ustawione, gdy usługa zaczęła czytać i jeszcze nie minęła pierwsza minuta
)

var definition = service.Definition{
	Name: "BlackboxSensors", Title: "Blackbox Sensors", Program: "blackbox-sensors.exe", Command: CommandService, Key: `SOFTWARE\Blackbox`, Delayed: true,
	Note: "Czyta temperatury, napięcia, wentylatory i stan dysków, a potem podaje je Blackboxowi. Niczego nie zmienia.",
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

// InstallDriver zleca instalację menedżerowi pakietów Windowsa. Winget pobiera oficjalny instalator
// i sprawdza jego sumę kontrolną, a zgodę administratora daje człowiek w oknie systemu.
func InstallDriver() error {
	output, err := run.Within(installLimit, "winget.exe", "install", "--id", "namazso.PawnIO", "--exact", "--source", "winget",
		"--silent", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity")
	if driverVersion() != "" {
		return nil
	}
	if err != nil && len(output) == 0 {
		return errors.New("nie ma tu winget. Pobierz sterownik z pawnio.eu, zainstaluj go i kliknij jeszcze raz")
	}
	return errors.New("instalacja PawnIO nie doszła do końca. Spróbuj jeszcze raz albo zainstaluj go ze strony pawnio.eu")
}

func lastFailure() string { return definition.Remembered(failureValue) }

// Known mówi, czy to komenda dla procesu z prawami administratora.
func Known(name string) bool {
	return name == CommandInstall || name == CommandRemove || name == CommandRetry
}

// Command wykonuje jedną czynność jako administrator. Powód niepowodzenia zostaje w rejestrze,
// skąd może go przeczytać zwykły proces.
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

// DriverReady mówi, czy jest sterownik sprzętu.
func DriverReady() bool { return driverVersion() != "" }
