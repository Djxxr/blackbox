// Package setup installs Blackbox in the system and removes it without a trace.
//
// The installed program is where only the administrator can write, so nothing on the user's account can swap the file
// that Windows later asks about running with administrator rights.
package setup

// Commands for the administrator process.
const (
	CommandInstall = "setup-install"
	CommandUpdate  = "setup-update"
	CommandRemove  = "setup-remove"
)

func Known(command string) bool {
	return command == CommandInstall || command == CommandUpdate || command == CommandRemove
}

// State says what is in the system.
type State struct {
	Here    bool   `json:"here"`    // this program runs from the place of installation
	Version string `json:"version"` // the installed version, empty when none
	Managed bool   `json:"managed"` // a package manager installed it, and that manager updates it
}

// Icon is set by the main program, because that is what contains it. The menu on Linux needs it.
var Icon []byte
