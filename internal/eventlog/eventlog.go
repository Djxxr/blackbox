// Package eventlog reads warnings and errors from the whole system log, on request, and explains the known ones.
//
// Package events picks from the log only what issues are made of. Here everything is visible, also the entries
// that are no cause for worry, because those most often scare someone who looks there for the first time.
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

// Entry is one log entry.
type Entry struct {
	Time    time.Time
	Level   Level
	Source  string
	ID      int // zero on Linux, because the journal doesn't number entries
	Log     string
	Message string
}

// Worry says what to do about it.
type Worry string

const (
	Ignore  Worry = "ignore"  // known noise, can be skipped
	Watch   Worry = "watch"   // matters when it keeps coming back or something doesn't work
	Act     Worry = "act"     // worth dealing with
	Unknown Worry = "unknown" // Blackbox doesn't know this entry and doesn't guess
)

// Group is the same entry, even if it appeared a thousand times.
type Group struct {
	Level   Level   `json:"level"`
	Source  string  `json:"source"`
	ID      int     `json:"id"`
	Log     string  `json:"log"`
	Count   int     `json:"count"`
	First   int64   `json:"first"`
	Last    int64   `json:"last"`
	Times   []int64 `json:"times"`   // from the newest
	Message string  `json:"message"` // the original of the newest entry
	Title   string  `json:"title"`   // empty when the entry isn't known
	Meaning string  `json:"meaning"`
	Step    string  `json:"step"`
	Worry   Worry   `json:"worry"`
}

const (
	mostTimes   = 50
	longestText = 2000
)

// Read returns entries from the given period, grouped. `cut` means there were more than Blackbox reads at once.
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
	return key + changing.ReplaceAllString(entry.Message, "#") // numbers and addresses change in every entry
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
