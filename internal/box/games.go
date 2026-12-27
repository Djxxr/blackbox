package box

import (
	"cmp"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"blackbox/internal/frames"
	"blackbox/internal/meter"
	"blackbox/internal/process"
	"blackbox/internal/record"
)

const (
	gamesFile    = "games.json"
	keepGames    = 60
	gamesBack    = 60 * 24 * time.Hour
	aroundFrame  = 2500 * time.Millisecond
	knownFor     = time.Hour
	tryAgain     = 10 * time.Minute
	leastInFront = 0.3 // tyle czasu program musi być na pierwszym planie, żeby uznać go za grę
	loudProgram  = 150 // promile CPU
)

// Played trzyma zmierzone gry i pilnuje pomiaru w tle.
type Played struct {
	mutex    sync.Mutex
	sessions []*frames.Session
	loaded   bool

	names   map[string]bool // gry, przy których włącza się pomiar
	namedAt time.Time
	running bool
	denied  bool
	triedAt time.Time
	stop    chan struct{}
}

// GamesPlayed zwraca zmierzone gry od najnowszej.
func (b *Box) GamesPlayed() []*frames.Session {
	b.played.mutex.Lock()
	defer b.played.mutex.Unlock()
	b.loadGames()
	return slices.Clone(b.played.sessions)
}

func (b *Box) loadGames() {
	if b.played.loaded {
		return
	}
	b.played.loaded = true
	if content, err := os.ReadFile(filepath.Join(b.directory, gamesFile)); err == nil {
		json.Unmarshal(content, &b.played.sessions)
	}
}

// Measuring mówi, czy pomiar w tle działa i czy Windows go zabronił.
func (b *Box) Measuring() (running, denied bool) {
	b.played.mutex.Lock()
	defer b.played.mutex.Unlock()
	return b.played.running, b.played.denied
}

// KeepGame zapisuje grę, jeśli to naprawdę była gra, i dopisuje powody przycięć z nagrań Blackboxa.
func (b *Box) KeepGame(session *frames.Session) error {
	if session == nil || b.keptGame(session) || session.Game == "" || strings.ContainsAny(session.Game, `/\\`) || !b.wasGame(session) {
		return nil
	}
	margin := aroundFrame.Milliseconds()
	samples := []record.Sample{}
	b.samples.Read(session.From-margin, session.To+margin, func(sample record.Sample) bool { // raz, bo każdy odczyt przegląda cały dzień
		sample.Procs = slices.Clone(sample.Procs)
		samples = append(samples, sample)
		return true
	})
	session.Explain(func(at int64) (string, bool) {
		from, _ := slices.BinarySearchFunc(samples, at-margin, func(sample record.Sample, at int64) int { return cmp.Compare(sample.Time, at) })
		to := from
		for to < len(samples) && samples[to].Time <= at+margin {
			to++
		}
		return stutterCause(session.Game, samples[from:to])
	})
	b.played.mutex.Lock()
	defer b.played.mutex.Unlock()
	b.loadGames()
	if slices.ContainsFunc(b.played.sessions, func(old *frames.Session) bool { return old.Game == session.Game && old.From == session.From }) {
		return nil
	}
	b.played.sessions = append(b.played.sessions, session)
	slices.SortFunc(b.played.sessions, func(a, c *frames.Session) int { return cmp.Compare(c.From, a.From) })
	oldest := time.Now().Add(-gamesBack).UnixMilli()
	b.played.sessions = slices.DeleteFunc(b.played.sessions, func(one *frames.Session) bool { return one.From < oldest })
	b.played.sessions = b.played.sessions[:min(len(b.played.sessions), keepGames)]
	content, err := json.Marshal(b.played.sessions)
	if err != nil {
		return err
	}
	return replace(filepath.Join(b.directory, gamesFile), content)
}

func isTool(name string) bool {
	return process.Protected(name) || slices.Contains(notGames, strings.ToLower(strings.TrimSuffix(name, ".exe")))
}

func (b *Box) keptGame(session *frames.Session) bool {
	return slices.ContainsFunc(b.GamesPlayed(), func(old *frames.Session) bool { return old.Game == session.Game && old.From == session.From })
}

// sameProgram porównuje nazwy bez rozszerzenia, bo MangoHud go nie zapisuje.
func sameProgram(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(strings.ToLower(a), ".exe"), strings.TrimSuffix(strings.ToLower(b), ".exe"))
}

// wasGame odsiewa przeglądarki, nagrywanie i okna, które tylko stały w tle.
func (b *Box) wasGame(session *frames.Session) bool {
	if b.Boost != nil && slices.Contains(b.Boost.Config().Games, session.Game) || session.Source == "MangoHud" {
		return true
	}
	if isTool(session.Game) {
		return false
	}
	front, all := 0, 0
	b.samples.Read(session.From, session.To, func(sample record.Sample) bool {
		all++
		if sameProgram(sample.Front, session.Game) {
			front++
		}
		return true
	})
	return all > 0 && float64(front)/float64(all) >= leastInFront
}

// stutterCause patrzy, co działo się wokół przycięcia. Podaje tylko to, co było zmierzone.
func stutterCause(game string, around []record.Sample) (string, bool) {
	var worst record.Sample
	known := false
	loud, loudest := "", uint16(0)
	for _, sample := range around {
		known = true
		worst.CPU, worst.Mem, worst.Disk = max(worst.CPU, sample.CPU), max(worst.Mem, sample.Mem), max(worst.Disk, sample.Disk)
		worst.Lag = max(worst.Lag, sample.Lag)
		for _, one := range sample.Procs {
			if !sameProgram(one.Name, game) && uint16(one.CPU) > loudest && !strings.EqualFold(one.Name, "blackbox.exe") {
				loud, loudest = one.Name, uint16(one.CPU)
			}
		}
	}
	switch {
	case !known:
		return "", false
	case int64(worst.Lag) >= 500:
		return "the whole computer froze, not just the game", true
	case worst.Mem >= 960:
		return "RAM was almost full", true
	case worst.Disk >= 900:
		return "the disk was working at 100%", true
	case loudest >= loudProgram:
		return strings.TrimSuffix(loud, ".exe") + " was working in the background", true
	case worst.CPU >= 950:
		return "the CPU was at 100%", true
	}
	return "", true
}

// followGames włącza pomiar, gdy działa znana gra, i wyłącza go po niej.
func (b *Box) followGames(running func(map[string]bool) map[string]bool, now time.Time) {
	if !frames.Supported {
		return
	}
	b.played.mutex.Lock()
	on := b.settings.Get().Frames
	if !on || b.played.running {
		if !on && b.played.stop != nil {
			close(b.played.stop)
			b.played.stop = nil
		}
		b.played.mutex.Unlock()
		return
	}
	if now.Sub(b.played.triedAt) < tryAgain && b.played.denied {
		b.played.mutex.Unlock()
		return
	}
	stale := now.Sub(b.played.namedAt) > knownFor
	b.played.mutex.Unlock()
	if stale {
		names := map[string]bool{}
		if b.Boost != nil {
			for _, name := range b.Boost.Config().Games {
				names[name] = true
			}
		}
		guessed, _ := b.Games()
		for _, name := range guessed {
			names[name] = true
		}
		b.played.mutex.Lock()
		b.played.names, b.played.namedAt = names, now
		b.played.mutex.Unlock()
	}
	b.played.mutex.Lock()
	defer b.played.mutex.Unlock()
	if len(b.played.names) == 0 || len(running(b.played.names)) == 0 {
		return
	}
	stop := make(chan struct{})
	b.played.running, b.played.denied, b.played.triedAt, b.played.stop = true, false, now, stop
	names := b.played.names
	go func() {
		quiet := 0
		watch := newRunning()
		err := frames.Run(stop, func(session *frames.Session) {
			if err := b.KeepGame(session); err != nil {
				log.Print("FPS: ", err)
			}
		}, func() bool { // po ostatniej grze nasłuch nie ma po co działać
			if watch(names) {
				quiet = 0
			} else {
				quiet++
			}
			return quiet < 6
		})
		b.played.mutex.Lock()
		defer b.played.mutex.Unlock()
		b.played.running, b.played.stop = false, nil
		b.played.denied = frames.Denied(err)
		if err != nil && !frames.Denied(err) {
			log.Print("FPS: ", err)
			b.played.denied = false
		}
	}()
}

// newRunning zwraca pytanie, czy któryś z programów jeszcze działa.
func newRunning() func(map[string]bool) bool {
	watch := meter.NewWatch()
	return func(names map[string]bool) bool {
		running, err := watch.Names()
		if err != nil {
			return true
		}
		for _, name := range running {
			if names[name] {
				return true
			}
		}
		return false
	}
}

var errNoGame = errors.New("this game isn't on the list")

// ForgetGame usuwa jeden pomiar.
func (b *Box) ForgetGame(game string, from int64) error {
	b.played.mutex.Lock()
	defer b.played.mutex.Unlock()
	b.loadGames()
	at := slices.IndexFunc(b.played.sessions, func(one *frames.Session) bool { return one.Game == game && one.From == from })
	if at < 0 {
		return errNoGame
	}
	b.played.sessions = slices.Delete(slices.Clone(b.played.sessions), at, at+1)
	content, err := json.Marshal(b.played.sessions)
	if err != nil {
		return err
	}
	return replace(filepath.Join(b.directory, gamesFile), content)
}
