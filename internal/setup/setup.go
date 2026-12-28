// Package setup installs Blackbox in the system and removes it without a trace.
package setup

const (
	CommandInstall = "setup-install"
	CommandUpdate  = "setup-update"
	CommandRemove  = "setup-remove"
)

func Known(command string) bool {
	return command == CommandInstall || command == CommandUpdate || command == CommandRemove
}

type State struct {
	Here    bool   `json:"here"`
	Version string `json:"version"`
	Managed bool   `json:"managed"`
}

var Icon []byte
