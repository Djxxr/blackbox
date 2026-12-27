package box

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/events"
	"blackbox/internal/meter"
	"blackbox/internal/optimize"
	"blackbox/internal/process"
	"blackbox/internal/record"
	"blackbox/internal/slow"
	"blackbox/internal/tune"
)

const (
	stableBack  = 14 * 24 * time.Hour
	weekBack    = 7 * 24 * time.Hour
	effectBack  = 3 * 24 * time.Hour // tyle przed zmianą i po niej porównuje Effect
	effectLeast = 900                // pomiarów po każdej stronie, około pół godziny
	heavyItem   = 150                // MB, od których zbędny program w autostarcie jest wart uwagi
	mostGames   = 8
	gamingGPU   = 500 // promile: tyle GPU zwykle zajmuje gra, a nie przeglądarka
	gamingTime  = 150 // pomiarów na pierwszym planie z takim GPU, około 5 minut
)

// Check sprawdza, co warto poprawić. Łączy ustawienia systemu z tym, co widać w nagraniach.
func (b *Box) Check() ([]tune.Finding, error) {
	now := time.Now()
	facts := tune.Gather()
	if volumes := meter.Volumes(); len(volumes) > 0 {
		facts.Free = float64(volumes[0].Free) / float64(volumes[0].Total)
	}
	facts.Updated = b.lastUpdate()
	diagnosis, err := b.Diagnose(now.Add(-stableBack), now)
	if err != nil {
		return nil, err
	}
	for _, issue := range diagnosis.Issues {
		if issue.Weight == diagnose.Serious && (issue.Area == diagnose.Hardware || issue.Area == diagnose.Shutdowns) {
			facts.Hardware++
		}
	}
	busy, err := b.slowTime(now.Add(-weekBack), now)
	if err != nil {
		return nil, err
	}
	days := map[string]bool{}
	for _, episode := range busy.episodes {
		if episode.Reason == slow.Lag {
			days[time.UnixMilli(episode.From).Format(time.DateOnly)] = true
		}
	}
	facts.FreezeDays = len(days)
	for _, hot := range busy.heat {
		if name := strings.ToUpper(string(hot.Part)); !slices.Contains(facts.Hot, name) {
			facts.Hot = append(facts.Hot, name)
		}
	}
	usual, err := b.usual(now)
	if err != nil {
		return nil, err
	}
	if usual.Known {
		facts.UsualMemory = usual.Mem
		usage, err := b.Load(now.Add(-weekBack).UnixMilli(), now.UnixMilli())
		if err != nil {
			return nil, err
		}
		if b.settings.Get().Window { // bez tego nie wiadomo, czego ktoś używa
			facts.KnownStartup = true
			facts.IdleStartup, facts.IdleMemory = idle(optimize.Startup(), usage)
		}
	}
	return facts.Check(), nil
}

// idle wybiera programy z autostartu, które zajmują RAM, a w ostatnim tygodniu ani razu nie były na pierwszym planie.
func idle(items []optimize.StartupItem, usage []Usage) (names []string, memory int) {
	for _, item := range items {
		for _, used := range usage {
			if item.Enabled && !item.Locked && !used.Used && used.Mem >= heavyItem && strings.EqualFold(used.Name, item.Program) &&
				!process.Protected(used.Name) && !slices.Contains(names, item.Name) {
				names = append(names, item.Name)
				memory += used.Mem
			}
		}
	}
	return names, memory
}

// Average to przeciętny stan komputera z jakiegoś czasu. Udziały są w promilach.
type Average struct {
	Samples int     `json:"samples"`
	CPU     int     `json:"cpu"`
	Mem     int     `json:"mem"`
	Disk    int     `json:"disk"`
	Freezes float64 `json:"freezes"` // freeze na 10 godzin nagrania
}

// Effect porównuje czas przed zmianą i po niej. Nie dowodzi, że to ona coś dała, bo komputer mógł po prostu robić co innego.
func (b *Box) Effect(at time.Time) (before, after Average, ready bool, err error) {
	limit := slow.For(b.settings.Get().Slow).Lag
	average := func(from, to time.Time) (Average, error) {
		var sum Average
		first, last, frozen := int64(0), int64(0), 0
		recorded := int64(0)
		err := b.samples.Read(from.UnixMilli(), to.UnixMilli(), func(sample record.Sample) bool {
			if first == 0 {
				first = sample.Time
			}
			if gap := sample.Time - last; last > 0 && gap < longestGap.Milliseconds() {
				recorded += gap
			}
			last = sample.Time
			sum.Samples++
			sum.CPU += int(sample.CPU)
			sum.Mem += int(sample.Mem)
			sum.Disk += int(sample.Disk)
			if int64(sample.Lag) >= limit {
				frozen++
			}
			return true
		})
		if sum.Samples > 0 {
			sum.CPU, sum.Mem, sum.Disk = sum.CPU/sum.Samples, sum.Mem/sum.Samples, sum.Disk/sum.Samples
		}
		if recorded > 0 {
			sum.Freezes = float64(frozen) * 10 * float64(time.Hour.Milliseconds()) / float64(recorded)
		}
		return sum, err
	}
	if before, err = average(at.Add(-effectBack), at); err != nil {
		return
	}
	end := at.Add(effectBack)
	if now := time.Now(); end.After(now) {
		end = now
	}
	after, err = average(at, end)
	return before, after, before.Samples >= effectLeast && after.Samples >= effectLeast, err
}

// notGames też potrafią mocno zająć GPU na pierwszym planie.
var notGames = []string{"chrome", "msedge", "firefox", "brave", "opera", "vivaldi", "explorer", "dwm", "obs64", "vlc", "mpv", "blender", "photoshop", "adobe premiere pro", "resolve", "afterfx", "discord", "steamwebhelper", "blackbox"}

// Games zgaduje gry po nagraniach: program długo na pierwszym planie, a GPU wtedy zajęte. To tylko podpowiedź.
func (b *Box) Games() ([]string, error) {
	front := map[string]int{}
	now := time.Now()
	err := b.samples.Read(now.Add(-stableBack).UnixMilli(), now.UnixMilli(), func(sample record.Sample) bool {
		if sample.Front != "" && sample.GPU != record.NoGPU && sample.GPU >= gamingGPU {
			front[sample.Front]++
		}
		return true
	})
	games := []string{}
	for name, count := range front {
		if count >= gamingTime && !process.Protected(name) && !slices.Contains(notGames, strings.ToLower(strings.TrimSuffix(name, ".exe"))) {
			games = append(games, name)
		}
	}
	slices.SortFunc(games, func(a, b string) int { return cmp.Or(cmp.Compare(front[b], front[a]), cmp.Compare(a, b)) })
	return games[:min(len(games), mostGames)], err
}

// tick mówi wentylatorom, pomiarowi FPS i Game boost, co teraz działa.
func (b *Box) tick(meter *meter.Meter) {
	running := func(names map[string]bool) map[string]bool {
		found := map[string]bool{}
		for name := range meter.Running(names) {
			found[name] = true
		}
		return found
	}
	if b.Cooling != nil {
		b.Cooling.Tick(running, time.Now())
	}
	b.followGames(running, time.Now())
	if b.Boost == nil {
		return
	}
	if names := b.Boost.Names(); names != nil {
		b.Boost.Tick(meter.Running(names))
	}
}

// lastUpdate podaje datę ostatniej poprawki Windowsa. Definicje Defendera przychodzą co dzień, więc się nie liczą.
func (b *Box) lastUpdate() time.Time {
	const defender = "KB2267602"
	b.mutex.Lock()
	defer b.mutex.Unlock()
	var last time.Time
	for _, event := range b.events {
		if event.Type == events.Updated && strings.Contains(event.Detail, "(KB") && !strings.Contains(event.Detail, defender) && event.Time.After(last) {
			last = event.Time
		}
	}
	return last
}
