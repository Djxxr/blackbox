// Package frames liczy klatki gier bez dotykania gry.
//
// Na Windowsie słucha zdarzeń, które grafika i tak zgłasza systemowi przy każdej klatce, tak samo jak PresentMon. Nic nie trafia do procesu gry,
// nie ma overlaya ani podmienionych plików. Na Linuksie takich zdarzeń dla zwykłego konta nie ma, więc czyta logi MangoHud, jeśli ktoś je włączył.
package frames

import (
	"math"
	"slices"
	"time"
)

const Command = "frames"

// Stutter to klatka, na którą trzeba było czekać wyraźnie dłużej niż na sąsiednie.
type Stutter struct {
	At    int64   `json:"at"`   // milisekundy od epoki
	Took  float64 `json:"took"` // milisekundy
	Usual float64 `json:"usual"`
	Cause string  `json:"cause"` // co widać w nagraniach z tej chwili, puste gdy nic
	Known bool    `json:"known"` // czy w ogóle były nagrania z tej chwili
}

// Session to jedna gra od włączenia do wyłączenia.
type Session struct {
	Game    string  `json:"game"`
	From    int64   `json:"from"`
	To      int64   `json:"to"`
	Frames  int     `json:"frames"`
	Average float64 `json:"average"` // FPS
	Low1    float64 `json:"low1"`    // średni FPS z najwolniejszego procenta klatek
	Low01   float64 `json:"low01"`
	Played  float64 `json:"played"` // sekundy bez ładowania i pauz

	Stutters []Stutter `json:"stutters"` // najgorsze, od najwcześniejszego
	Many     int       `json:"many"`     // wszystkie
	Line     []Dot     `json:"line"`
	Lost     int64     `json:"lost"`
	Causes   []Cause   `json:"causes"`
	Source   string    `json:"source"`
}

// Dot to kawałek gry: średni FPS i najgorsza klatka.
type Dot struct {
	At    int64   `json:"at"`
	FPS   float64 `json:"fps"`
	Worst float64 `json:"worst"` // FPS odpowiadający najdłuższej klatce
}

// Cause to powód i liczba przycięć, które wypadły w jego trakcie.
type Cause struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

const (
	pause        = 1500 * time.Millisecond // dłuższa przerwa to ładowanie, alt-tab albo menu, a nie klatka
	stutterRatio = 2.0
	stutterMore  = 10 * time.Millisecond
	stutterFrom  = 25 * time.Millisecond // krótszej klatki prawie nikt nie zauważy
	neighbours   = 30
	mostStutters = 120
	lineDots     = 240
	baseline     = 60
	moreOften    = 1.5
	leastFrames  = 600
	calmAfter    = 100 * time.Millisecond // jedno szarpnięcie bywa kilkoma klatkami naraz
)

// Analyze liczy wynik z chwil, w których gra oddawała klatki. Zwraca nil, gdy jest ich za mało.
func Analyze(game string, start time.Time, moments []time.Duration) *Session {
	if len(moments) < leastFrames {
		return nil
	}
	session := &Session{Game: game, From: start.Add(moments[0]).UnixMilli(), To: start.Add(moments[len(moments)-1]).UnixMilli(), Stutters: []Stutter{}, Line: []Dot{}, Causes: []Cause{}}
	lengths := make([]time.Duration, 0, len(moments)-1)
	ends := make([]time.Duration, 0, len(moments)-1)
	var played time.Duration
	for i := 1; i < len(moments); i++ {
		length := moments[i] - moments[i-1]
		if length <= 0 || length >= pause {
			continue
		}
		lengths, ends = append(lengths, length), append(ends, moments[i])
		played += length
	}
	if len(lengths) < leastFrames-1 {
		return nil
	}
	session.Frames, session.Played = len(lengths), played.Seconds()
	session.Average = float64(len(lengths)) / played.Seconds()
	sorted := slices.Clone(lengths)
	slices.SortFunc(sorted, func(a, b time.Duration) int { return int(b - a) })
	low := func(part int) float64 {
		count := max(1, len(sorted)/part)
		var total time.Duration
		for _, length := range sorted[:count] {
			total += length
		}
		return float64(count) / total.Seconds()
	}
	session.Low1, session.Low01 = low(100), low(1000)

	window := make([]time.Duration, 0, neighbours)
	last := time.Duration(math.MinInt64 / 2)
	for i, length := range lengths {
		if length >= stutterFrom && i >= neighbours {
			window = append(window[:0], lengths[i-neighbours:i]...)
			slices.Sort(window)
			usual := window[neighbours/2]
			if float64(length) >= stutterRatio*float64(usual) && length-usual >= stutterMore {
				if ends[i]-length-last < calmAfter {
					last = ends[i]
					if own := &session.Stutters[len(session.Stutters)-1]; own.Took < milliseconds(length) {
						own.Took = milliseconds(length)
					}
					continue
				}
				last = ends[i]
				session.Stutters = append(session.Stutters, Stutter{At: start.Add(ends[i] - length).UnixMilli(), Took: milliseconds(length), Usual: milliseconds(usual)})
			}
		}
	}
	session.Many = len(session.Stutters)
	if session.Many > mostStutters {
		slices.SortFunc(session.Stutters, func(a, b Stutter) int { return int(1000 * (b.Took - a.Took)) })
		session.Stutters = slices.Clone(session.Stutters[:mostStutters])
		slices.SortFunc(session.Stutters, func(a, b Stutter) int { return int(a.At - b.At) })
	}

	piece := max(time.Second, (ends[len(ends)-1]-ends[0])/lineDots)
	for i := 0; i < len(lengths); {
		from, count, total, worst := ends[i], 0, time.Duration(0), time.Duration(0)
		for ; i < len(lengths) && ends[i]-from < piece; i++ {
			count++
			total += lengths[i]
			worst = max(worst, lengths[i])
		}
		session.Line = append(session.Line, Dot{start.Add(from).UnixMilli(), float64(count) / total.Seconds(), 1 / worst.Seconds()})
	}
	return session
}

func milliseconds(length time.Duration) float64 { return float64(length) / float64(time.Millisecond) }

// Explain dopisuje powody. `look` mówi, co działo się w danej chwili: powód albo pusty tekst, i czy w ogóle było co czytać.
func (s *Session) Explain(look func(at int64) (cause string, known bool)) {
	// Coś, co trwa przez całą grę, trwa też podczas przycięć i niczego nie tłumaczy. Liczy się to, co jest przy nich częściej niż zwykle.
	usual := map[string]float64{}
	for i := range int64(baseline) {
		if cause, _ := look(s.From + (s.To-s.From)*(2*i+1)/(2*baseline)); cause != "" {
			usual[cause] += 1.0 / baseline
		}
	}
	counts := map[string]int{}
	for i := range s.Stutters {
		stutter := &s.Stutters[i]
		stutter.Cause, stutter.Known = look(stutter.At)
		if stutter.Cause != "" {
			counts[stutter.Cause]++
		}
	}
	s.Causes = []Cause{}
	for text, count := range counts {
		if float64(count)/float64(len(s.Stutters)) < moreOften*usual[text] {
			for i := range s.Stutters {
				if s.Stutters[i].Cause == text {
					s.Stutters[i].Cause = ""
				}
			}
			continue
		}
		s.Causes = append(s.Causes, Cause{text, count})
	}
	slices.SortFunc(s.Causes, func(a, b Cause) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		if a.Text < b.Text {
			return -1
		}
		return 1
	})
}
