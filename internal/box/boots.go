package box

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"blackbox/internal/boots"
	"blackbox/internal/deep"
	"blackbox/internal/record"
)

const (
	bootsFile  = "boots.json"
	bootsBack  = 60 * 24 * time.Hour
	bootsAgain = 6 * time.Hour // signing in again, or a log the Watch service has just read
	soon       = 15 * time.Minute
)

// Boots returns known starts, from the oldest.
func (b *Box) Boots() []boots.Boot {
	b.bootMutex.Lock()
	defer b.bootMutex.Unlock()
	return slices.Clone(b.loadBoots())
}

func (b *Box) loadBoots() []boots.Boot {
	if b.boots == nil {
		b.boots = []boots.Boot{}
		if content, err := os.ReadFile(filepath.Join(b.directory, bootsFile)); err == nil {
			json.Unmarshal(content, &b.boots)
		}
	}
	return b.boots
}

func (b *Box) addBoots(fresh ...boots.Boot) {
	b.bootMutex.Lock()
	defer b.bootMutex.Unlock()
	list, changed := boots.Add(b.loadBoots(), fresh...)
	if !changed {
		return
	}
	b.boots = list
	content, err := json.Marshal(list)
	if err == nil {
		err = replace(filepath.Join(b.directory, bootsFile), content)
	}
	if err != nil {
		log.Printf("Starts of the computer: %v", err)
	}
}

// followBoots measures the current start as soon as it is over, and the earlier ones from the recordings.
func (b *Box) followBoots() {
	now := time.Now()
	if now.Before(b.bootsNext) || !b.settings.Get().EventLog {
		return
	}
	starts, err := boots.Starts(now.Add(-bootsBack))
	if err != nil && len(starts) == 0 {
		b.bootsNext = now.Add(bootsAgain)
		return
	}
	known, pending := b.Boots(), false
	var fresh []boots.Boot
	for _, start := range starts {
		at, signIn := time.UnixMilli(start.At), time.UnixMilli(start.SignIn)
		if start.SignIn > 0 && now.Sub(signIn) < boots.Conclusive || start.SignIn == 0 && now.Sub(at) < soon {
			pending = true // this one isn't over yet
			continue
		}
		if slices.ContainsFunc(known, func(old boots.Boot) bool {
			return old.SignIn == start.SignIn && (start.SignIn > 0 || old.At == start.At)
		}) {
			continue
		}
		one := boots.Boot{Start: start, Busy: []boots.Busy{}, Slow: []deep.Slow{}}
		if start.SignIn > 0 {
			var samples []record.Sample
			b.samples.Read(start.SignIn, signIn.Add(boots.Conclusive).UnixMilli(), func(sample record.Sample) bool {
				samples = append(samples, sample)
				return true
			})
			if settled, busy := boots.Settle(start.SignIn, samples); settled > 0 {
				one.Settled, one.Busy = settled, busy
			}
		}
		if run, ok := boots.Now(start); ok {
			one.Total, one.Desktop, one.Slow, one.Update = run.Total, run.Desktop, run.Slow, run.Update
		}
		fresh = append(fresh, one)
	}
	b.addBoots(fresh...)
	if b.Watch != nil {
		b.addBoots(boots.From(b.Watch.Boots())...)
	}
	if !pending {
		b.bootsNext = now.Add(bootsAgain)
	}
}

// SlowerStart says since when starts take longer, or gives nil.
func (b *Box) SlowerStart() *boots.Trend { return boots.Slower(b.Boots(), time.Now()) }

func (b *Box) eraseBoots() {
	b.bootMutex.Lock()
	defer b.bootMutex.Unlock()
	b.boots = []boots.Boot{}
	b.bootsNext = time.Now().Add(bootsAgain)
}
