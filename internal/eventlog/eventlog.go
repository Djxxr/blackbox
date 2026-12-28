// Package eventlog reads warnings and errors from the whole system log, on request, and explains the known ones.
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

type Entry struct {
	Time    time.Time
	Level   Level
	Source  string
	ID      int
	Log     string
	Message string
}

type Worry string

const (
	Ignore  Worry = "ignore"
	Watch   Worry = "watch"
	Act     Worry = "act"
	Unknown Worry = "unknown"
)

type Group struct {
	Level   Level   `json:"level"`
	Source  string  `json:"source"`
	ID      int     `json:"id"`
	Log     string  `json:"log"`
	Count   int     `json:"count"`
	First   int64   `json:"first"`
	Last    int64   `json:"last"`
	Times   []int64 `json:"times"`
	Message string  `json:"message"`
	Title   string  `json:"title"` // empty when the entry isn't known
	Meaning string  `json:"meaning"`
	Step    string  `json:"step"`
	Worry   Worry   `json:"worry"`
}

const (
	mostTimes   = 50
	longestText = 2000
)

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
	return key + changing.ReplaceAllString(entry.Message, "#")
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
