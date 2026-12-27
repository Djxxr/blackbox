// Package eventlog czyta ostrzeżenia i błędy z całego dziennika systemu, na żądanie, i tłumaczy te znane.
//
// Pakiet events wybiera z dziennika tylko to, z czego powstają issues. Tutaj widać wszystko, także wpisy,
// którymi nie trzeba się przejmować, bo to one najczęściej straszą kogoś, kto pierwszy raz tam zajrzał.
package eventlog

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Level int

const (
	Critical Level = 1
	Error    Level = 2
	Warning  Level = 3
)

// Entry to jeden wpis dziennika.
type Entry struct {
	Time    time.Time
	Level   Level
	Source  string
	ID      int // zero na Linuksie, bo journal nie numeruje wpisów
	Log     string
	Message string
}

// Worry mówi, co z tym zrobić.
type Worry string

const (
	Ignore  Worry = "ignore"  // znany szum, można pominąć
	Watch   Worry = "watch"   // ma znaczenie, gdy wraca albo gdy coś nie działa
	Act     Worry = "act"     // warto się tym zająć
	Unknown Worry = "unknown" // Blackbox nie zna tego wpisu i nie zgaduje
)

// Group to ten sam wpis, choćby pojawił się tysiąc razy.
type Group struct {
	Level   Level   `json:"level"`
	Source  string  `json:"source"`
	ID      int     `json:"id"`
	Log     string  `json:"log"`
	Count   int     `json:"count"`
	First   int64   `json:"first"`
	Last    int64   `json:"last"`
	Times   []int64 `json:"times"`   // od najnowszego
	Message string  `json:"message"` // oryginał najnowszego wpisu
	Title   string  `json:"title"`   // puste, gdy wpis jest nieznany
	Meaning string  `json:"meaning"`
	Step    string  `json:"step"`
	Worry   Worry   `json:"worry"`
}

const (
	mostTimes   = 50
	longestText = 2000
)

// Read zwraca wpisy z podanego okresu, pogrupowane. `cut` znaczy, że było ich więcej, niż Blackbox czyta naraz.
func Read(from time.Time) (groups []Group, cut bool, err error) {
	entries, cut, err := collect(from)
	return gather(entries), cut, err
}

var changing = regexp.MustCompile(`0x[0-9a-fA-F]+|[0-9a-fA-F]{8,}|\d+`)

func keyOf(entry Entry) string {
	key := strings.ToLower(entry.Source) + "\x00"
	if entry.ID != 0 {
		return key + strconv.Itoa(entry.ID) + "/" + strconv.Itoa(int(entry.Level))
	}
	return key + changing.ReplaceAllString(entry.Message, "#") // liczby i adresy zmieniają się w każdym wpisie
}

func gather(entries []Entry) []Group {
	slices.SortStableFunc(entries, func(a, b Entry) int { return b.Time.Compare(a.Time) })
	order, found := []string{}, map[string]*Group{}
	for _, entry := range entries {
		key, at := keyOf(entry), entry.Time.UnixMilli()
		group := found[key]
		if group == nil {
			group = &Group{
				Level: entry.Level, Source: entry.Source, ID: entry.ID, Log: entry.Log, Last: at,
				Message: shorten(entry.Message), Worry: Unknown,
			}
			if known, ok := explain(entry); ok {
				group.Title, group.Meaning, group.Step, group.Worry = known.title, known.meaning, known.step, known.worry
			}
			found[key] = group
			order = append(order, key)
		}
		group.Count++
		group.First = at
		if len(group.Times) < mostTimes {
			group.Times = append(group.Times, at)
		}
	}
	groups := make([]Group, 0, len(order))
	for _, key := range order {
		groups = append(groups, *found[key])
	}
	rank := map[Worry]int{Act: 0, Watch: 1, Unknown: 2, Ignore: 3}
	slices.SortStableFunc(groups, func(a, b Group) int {
		return cmp.Or(cmp.Compare(rank[a.Worry], rank[b.Worry]), cmp.Compare(a.Level, b.Level), cmp.Compare(b.Last, a.Last))
	})
	return groups
}

func shorten(text string) string {
	if runes := []rune(text); len(runes) > longestText {
		return string(runes[:longestText]) + "…"
	}
	return text
}

type known struct {
	worry                Worry
	title, meaning, step string
}
