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

type kept struct {
	Seen   time.Time      `json:"seen"`
	Caught []trace.Caught `json:"caught"`
}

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
