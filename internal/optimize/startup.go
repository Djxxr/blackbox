// Package optimize shows what can be relieved, and does it only on a clear command.
package optimize

import (
	"errors"
	"slices"
	"strings"
)

type StartupItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Program string `json:"program"`
	Enabled bool   `json:"enabled"`
	Locked  bool   `json:"locked"`
}

var ErrUnknown = errors.New("this entry is no longer in autostart")

func Startup() []StartupItem {
	items := startup()
	slices.SortFunc(items, func(a, b StartupItem) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return items
}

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
