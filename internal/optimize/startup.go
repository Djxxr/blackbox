// Package optimize pokazuje, co można odciążyć, i robi to tylko na wyraźne polecenie.
// Autostart daje się włączyć z powrotem, a sprzątanie dotyczy wyłącznie wymienionych miejsc.
package optimize

import (
	"errors"
	"slices"
	"strings"
)

// StartupItem to program uruchamiany razem z systemem.
type StartupItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Program string `json:"program"` // nazwa pliku, po niej widać zużycie w nagraniach
	Enabled bool   `json:"enabled"`
	// Locked: wpis dotyczy wszystkich kont, więc zmienić go może tylko administrator.
	Locked bool `json:"locked"`
}

var ErrUnknown = errors.New("this entry is no longer in autostart")

func Startup() []StartupItem {
	items := startup()
	slices.SortFunc(items, func(a, b StartupItem) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return items
}

// SetStartup włącza albo wyłącza wpis. Samego wpisu nie usuwa, więc zawsze da się to cofnąć.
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

// programOf wyciąga nazwę pliku z polecenia, także gdy ścieżka jest w cudzysłowie albo ma spacje.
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
