package box

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"blackbox/internal/trace"
)

const (
	caughtFile  = "caught.json"
	caughtEvery = time.Minute
	caughtKept  = 90 * 24 * time.Hour
)

// kept is freezes copied from the watcher, so that they stay after it is turned off and disappear together with the history.
type kept struct {
	Seen   time.Time      `json:"seen"` // everything up to this moment has been copied
	Caught []trace.Caught `json:"caught"`
}

// Caught returns freezes that were noticed by themselves, from the oldest.
func (b *Box) Caught() []trace.Caught {
	b.caughtMutex.Lock()
	defer b.caughtMutex.Unlock()
	return slices.Clone(b.loadCaught().Caught)
}

func (b *Box) loadCaught() *kept {
	if b.caught == nil {
		b.caught = &kept{}
		if content, err := os.ReadFile(filepath.Join(b.directory, caughtFile)); err == nil {
			json.Unmarshal(content, b.caught)
		}
	}
	return b.caught
}

// followCaught copies new freezes and tells about the newest one.
func (b *Box) followCaught() {
	if b.Watch == nil {
		return
	}
	b.caughtMutex.Lock()
	known := b.loadCaught()
	fresh := b.Watch.Caught(known.Seen)
	if len(fresh) > 0 {
		last := fresh[len(fresh)-1]
		known.Seen = last.At
		known.Caught = slices.DeleteFunc(append(known.Caught, fresh...), func(one trace.Caught) bool { return time.Since(one.At) > caughtKept })
		if content, err := json.Marshal(known); err == nil {
			replace(filepath.Join(b.directory, caughtFile), content)
		}
	}
	b.caughtMutex.Unlock()
	if len(fresh) > 0 && time.Since(fresh[len(fresh)-1].At) < 10*time.Minute {
		last := fresh[len(fresh)-1]
		text := "Click to see what is known about it."
		if name, what, _ := last.Blames(); name != "" {
			text = "Working at that time: " + name + "."
			if what != "" {
				text = "Working at that time: " + name + " (" + what + ")."
			}
		}
		b.tell(Alert{Title: last.Title(), Text: text, Place: "issues"})
	}
}

// eraseCaught forgets the freezes, also those the watcher still remembers.
func (b *Box) eraseCaught() error {
	b.caughtMutex.Lock()
	defer b.caughtMutex.Unlock()
	b.caught = &kept{Seen: time.Now()}
	content, err := json.Marshal(b.caught)
	if err != nil {
		return err
	}
	return replace(filepath.Join(b.directory, caughtFile), content)
}
