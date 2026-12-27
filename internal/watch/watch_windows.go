package watch

import (
	"os"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/service"
)

const failureValue = "Failure"

type inside struct{}

var definition = service.Definition{
	Name: "BlackboxWatch", Title: "Blackbox Watch", Program: "blackbox-watch.exe", Command: CommandService, Key: `SOFTWARE\Blackbox Watch`, Delayed: true,
	// The first one lets the service hear the kernel, the second one shows where each driver lies in memory.
	Privileges: []string{"SeSystemProfilePrivilege", "SeDebugPrivilege"},
	Note:       "Listens for freezes and notes which driver or disk was working then. Also reads how long Windows takes to start. It changes nothing.",
}

func path() string {
	folder, err := service.Folder()
	if err != nil {
		return ""
	}
	return in(folder)
}

func (m *Manager) path() string { return path() }

func (m *Manager) current() State {
	status := definition.Status()
	state := State{On: status != service.Missing, Running: status == service.Running, Admin: true}
	if !state.On {
		return state
	}
	record, err := load(path())
	state.Problem = record.Problem
	state.Outdated = err == nil && record.Version != m.Version
	if !state.Running && state.Problem == "" {
		state.Problem = definition.Remembered(failureValue)
	}
	return state
}

func (m *Manager) Set(on bool) error {
	if on {
		return m.work("Installing the Blackbox Watch service. Windows will ask for approval.", func() error { return m.Elevate(CommandInstall) },
			func(state State) bool { return state.Running && !state.Outdated })
	}
	return m.work("Removing the service. Windows will ask for approval.", func() error { return m.Elevate(CommandRemove) },
		func(state State) bool { return !state.On })
}

// Follow has nothing to do on Windows, where the service watches.
func (m *Manager) Follow(bool) {}

// Known says whether this is a command for a process with administrator rights.
func Known(name string) bool { return name == CommandInstall || name == CommandRemove }

// Command does one thing as administrator.
func Command(name string) error {
	definition.Forget(failureValue)
	var err error
	if name == CommandInstall {
		err = definition.Install()
	} else {
		if err = definition.Stop(); err == nil {
			os.Remove(path())
			os.Remove(path() + ".new")
			err = definition.Remove()
		}
	}
	if err != nil {
		definition.Remember(failureValue, err.Error())
	}
	return err
}

// Serve runs as a Windows service until it is stopped.
func Serve(version string) error {
	return service.Serve(definition, service.Events{}, func(stop <-chan struct{}) error { return follow(version, path(), stop, func(bool) {}) },
		func(err error) { definition.Remember(failureValue, err.Error()) })
}

const (
	bootsFirst = 5 * time.Minute // Windows writes about a start only when it is over
	bootsAgain = 2 * time.Hour   // after Fast Startup the service goes on as if nothing had happened
)

// followBoots reads the boot log from time to time, because a standard account can't see it.
func followBoots(stop <-chan struct{}, keep func([]deep.BootRun)) {
	for wait := bootsFirst; ; wait = bootsAgain {
		select {
		case <-stop:
			return
		case <-time.After(wait):
		}
		if boots, err := deep.BootLog(); err == nil {
			keep(boots)
		}
	}
}
