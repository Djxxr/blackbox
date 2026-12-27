// Package optimize shows what can be relieved, and does it only on a clear command.
// Startup can be turned back on, and cleaning concerns only the listed places.
package optimize

import (
	"errors"
	"slices"
	"strings"
)

// StartupItem is a program started together with the system.
type StartupItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Program string `json:"program"` // file name, by which its use can be found in the recordings
	Enabled bool   `json:"enabled"`
	// Locked: the entry concerns all accounts, so only the administrator can change it.
	Locked bool `json:"locked"`
}

var ErrUnknown = errors.New("this entry is no longer in autostart")

func Startup() []StartupItem {
	items := startup()
	slices.SortFunc(items, func(a, b StartupItem) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return items
}

// SetStartup turns an entry on or off. It doesn't remove the entry itself, so this can always be undone.
func SetStartup(id string, on bool) error {
	for _, item := range startup() {
		if item.ID != id {
			continue
		}
		if item.Locked {
			return errors.New("only an administrator can change this entry")
		}
		return setStartup(item, on)
	}
	return ErrUnknown
}

// programOf takes the file name out of a command, also when the path is quoted or has spaces.
func programOf(command string) string {
	command = strings.TrimSpace(command)
	path := command
	if rest, quoted := strings.CutPrefix(command, `"`); quoted {
		path, _, _ = strings.Cut(rest, `"`)
	} else if at := strings.Index(strings.ToLower(command), ".exe"); at >= 0 {
		path = command[:at+4]
	} else {
		path, _, _ = strings.Cut(command, " ")
	}
	return path[strings.LastIndexAny(path, `\/`)+1:]
}
