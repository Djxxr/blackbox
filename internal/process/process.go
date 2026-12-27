// Package process zamyka programy i zmniejsza ich pierwszeństwo, zawsze na wyraźne polecenie.
// Programów, bez których system przestaje działać albo być chroniony, nie rusza wcale.
package process

import (
	"errors"
	"strings"
	"sync"
	"time"

	"blackbox/internal/meter"
)

var (
	ErrProtected = errors.New("the system needs this program or it protects the system, so Blackbox leaves it alone")
	ErrGone      = errors.New("this program is no longer running")
)

const (
	politeWait = 4 * time.Second // tyle ma program, żeby zamknąć się sam
	checkEvery = 100 * time.Millisecond
)

var ending sync.Mutex // jedno zamykanie naraz

// Protected mówi, czy programu nie wolno zamykać ani spowalniać.
func Protected(name string) bool { return untouchable[strings.ToLower(name)] }

// End prosi program o zamknięcie, a z `force` kończy go od razu. Zwraca, ile procesów zostało.
func End(group meter.Group, force bool) (left int, err error) {
	if Protected(group.Name) {
		return len(group.IDs), ErrProtected
	}
	ending.Lock()
	defer ending.Unlock()
	if force {
		for _, id := range group.IDs {
			if failure := kill(id); failure != nil && alive(id) {
				err = errors.Join(err, failure)
			}
		}
	} else {
		ask(group.IDs)
	}
	for deadline := time.Now().Add(politeWait); ; time.Sleep(checkEvery) {
		left = 0
		for _, id := range group.IDs {
			if alive(id) {
				left++
			}
		}
		if left == 0 || time.Now().After(deadline) {
			break
		}
	}
	if left == 0 {
		err = nil
	}
	return left, err
}
