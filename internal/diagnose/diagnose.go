// Package diagnose turns log entries and samples into issues described in plain language.
//
// One rule applies: Facts hold only what the system recorded or Blackbox measured.
// Every explanation, even a very likely one, goes to Causes with the strength of the lead and a reason.
package diagnose

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"blackbox/internal/boots"
	"blackbox/internal/deep"
	"blackbox/internal/events"
	"blackbox/internal/sensors"
	"blackbox/internal/slow"
	"blackbox/internal/trace"
)

type Weight string

const (
	Serious Weight = "serious" // threatens data loss, or keeps coming back and interrupts work
	Notable Weight = "notable" // worth a look
	Minor   Weight = "minor"   // good to know
)

type Area string

const (
	Shutdowns Area = "shutdowns"
	Programs  Area = "programs"
	Freezes   Area = "freezes"
	Hardware  Area = "hardware"
	Updates   Area = "updates"
)

// Areas in the order in which the window shows them.
var Areas = []struct {
	ID    Area   `json:"id"`
	Title string `json:"title"`
}{
	{Shutdowns, "Shutdowns and BSODs"},
	{Programs, "Crashes"},
	{Freezes, "Freezes and load"},
	{Hardware, "Hardware"},
	{Updates, "Updates"},
}

// Part is a place on the diagram of the computer where the window shows an issue.
type Part string

const (
	CPU    Part = "cpu"
	RAM    Part = "ram"
	GPU    Part = "gpu"
	Disk   Part = "disk"
	Power  Part = "power"
	Board  Part = "board" // hardware, but it isn't known which
	System Part = "system"
)

// Strength says how strong a lead is. Certainty isn't on this list on purpose.
type Strength string

const (
	Strong   Strength = "strong"
	Possible Strength = "possible"
	Weak     Strength = "weak"
)

type Cause struct {
	Text     string   `json:"text"`
	Strength Strength `json:"strength"`
	Why      string   `json:"why"`
}

// Record is one raw entry, for someone who wants to look deeper.
type Record struct {
	Time   time.Time      `json:"time"`
	Source string         `json:"source"`
	Fields []events.Field `json:"fields"`
}

// Issue is one issue, even if it happened many times.
type Issue struct {
	ID      string   `json:"id"`
	Area    Area     `json:"area"`
	Part    Part     `json:"part"`
	Weight  Weight   `json:"weight"`
	Title   string   `json:"title"`
	Meaning string   `json:"meaning"`
	Count   int      `json:"count"`
	Times   []int64  `json:"times"` // from the newest, a few hundred at most
	Until   int64    `json:"until"` // end of the newest one, for freezes
	Facts   []string `json:"facts"`
	Causes  []Cause  `json:"causes"`
	Steps   []string `json:"steps"`
	Unknown string   `json:"unknown"` // what can't be established from this data
	Records []Record `json:"records"`
	Onset   *Onset   `json:"onset,omitempty"` // nil when there is no clear beginning
}

// Change is something that changed in the system and may be related to the issue.
type Change struct {
	Time   time.Time
	Title  string
	Detail string
}

// Reading is the samples from the last minute before the event.
type Reading struct {
	Last                time.Time // the last sample before the event
	CPU, Mem, Disk, GPU int       // per mille, and -1 means no sample
	GPUTemp             int
	Lag                 int // the longest delay of a sample in milliseconds
	Front               string
	Sensors             []sensors.Reading
}

// Test is loading the computer on purpose with a stability test.
type Test struct {
	From, To time.Time
	Where    string // the stage at which it ended
	Bad      bool
	Title    string
}

// Evidence is everything an explanation may be based on.
type Evidence struct {
	Windows  bool
	Events   []events.Event
	Episodes []slow.Episode
	Heat     []sensors.Hot
	Changes  []Change
	Deep     *deep.Report // nil when nobody ran a Deep scan
	Tests    []Test
	Caught   []trace.Caught // freezes noticed by the watcher
	Starts   *boots.Trend   // nil when the computer doesn't start slower than it used to
	// Known is the start of the log, and Recorded the start of recordings. Before them, no issue proves nothing.
	Known, Recorded time.Time
	Now             time.Time
	Earlier         []events.Event                               // older than the examined period, for finding the beginning
	Before          func(earliest, at time.Time) (Reading, bool) // the last minute of samples from this range
}

const (
	sameCrash  = 15 * time.Minute // the system may write two entries about one crash this far apart
	mostRecord = 20
	mostTimes  = 200
)

// group gathers the occurrences of one issue, from the oldest.
type group struct {
	events   []events.Event
	episodes []slow.Episode
}

// Issues returns issues from the most important, and equally important ones from the newest.
func Issues(evidence Evidence) []Issue {
	groups := map[string]*group{}
	at := func(key string) *group {
		if groups[key] == nil {
			groups[key] = &group{}
		}
		return groups[key]
	}
	for _, event := range evidence.Events {
		if _, known := rules[event.Type]; known && !evidence.echo(event) {
			found := at(keyOf(event))
			found.events = append(found.events, event)
		}
	}
	for _, episode := range evidence.Episodes {
		if key, worth := episodeKey(episode); worth && !(episode.Reason == slow.Lag && covers(evidence.Caught, episode.From, episode.To)) {
			found := at(key)
			found.episodes = append(found.episodes, episode)
		}
	}
	issues := []Issue{}
	for key, found := range groups {
		var issue Issue
		if len(found.episodes) > 0 {
			issue = explainEpisodes(found.episodes)
			issue.Onset = onset(ascending(issue.Times), evidence.Recorded, evidence.Changes, issue.Part, "", evidence.Now)
		} else {
			issue = explainEvents(found.events, evidence)
			times := ascending(issue.Times)
			older := []events.Event{}
			for _, event := range evidence.Earlier {
				if _, known := rules[event.Type]; known && keyOf(event) == key {
					older = append(older, event)
				}
			}
			times = append(ascending(occurrences(older)), times...)
			issue.Onset = onset(times, evidence.Known, evidence.Changes, issue.Part, found.events[len(found.events)-1].Program, evidence.Now)
		}
		issue.ID = key
		issues = append(issues, issue)
	}
	issues = append(issues, frozen(evidence.Caught, evidence)...)
	issues = append(issues, heat(evidence.Heat)...)
	issues = append(issues, slowerStart(evidence)...)
	issues = append(issues, diskHealth(evidence.Deep)...)
	order := map[Weight]int{Serious: 0, Notable: 1, Minor: 2}
	slices.SortFunc(issues, func(a, b Issue) int {
		return cmp.Or(cmp.Compare(order[a.Weight], order[b.Weight]), cmp.Compare(b.Times[0], a.Times[0]), cmp.Compare(a.ID, b.ID))
	})
	return issues
}

// echo recognizes an entry about a sudden power-off that only repeats a Blue Screen from a moment before.
func (e Evidence) echo(event events.Event) bool {
	return event.Type == events.PowerLoss && slices.ContainsFunc(e.Events, func(other events.Event) bool {
		return other.Type == events.BlueScreen && other.Time.Sub(event.Time).Abs() < sameCrash
	})
}

func ascending(times []int64) []time.Time {
	result := make([]time.Time, 0, len(times))
	for _, at := range slices.Backward(times) {
		result = append(result, time.UnixMilli(at))
	}
	return result
}

// keyOf decides which events are the same issue. The key is also the permanent address of the issue in the window.
func keyOf(event events.Event) string {
	detail := ""
	switch event.Type {
	case events.AppCrash, events.AppHang, events.ServiceCrash, events.OutOfMemory, events.UpdateFailed:
		detail = strings.ToLower(event.Program)
	case events.BlueScreen:
		detail = event.Code
	}
	return string(event.Type) + ":" + detail
}

func explainEvents(found []events.Event, evidence Evidence) Issue {
	rule := rules[found[0].Type]
	times := occurrences(found)
	last := found[len(found)-1]
	issue := Issue{Area: rule.area, Part: rule.part, Weight: rule.weight, Until: times[0], Count: len(times)}
	issue.Times = times[:min(len(times), mostTimes)]
	rule.explain(&issue, incident{
		Evidence: evidence, last: last, all: found, count: len(times), first: found[0].Time,
	})
	issue.tested(evidence.Tests, last)
	for _, event := range slices.Backward(found) {
		if len(issue.Records) == mostRecord {
			break
		}
		issue.Records = append(issue.Records, Record{event.Time, event.Source, fieldsOf(event)})
	}
	return issue.complete()
}

// tested joins a crash with a stability test: either it happened during one, or its result says something about it.
func (issue *Issue) tested(tests []Test, last events.Event) {
	if !slices.Contains([]events.Type{events.BlueScreen, events.PowerLoss, events.HardwareError, events.GraphicsReset}, last.Type) {
		return
	}
	for _, test := range tests {
		if last.Time.After(test.From) && last.Time.Before(test.To.Add(sameCrash)) {
			issue.Facts = append(issue.Facts, "This happened during the stability test, at the “"+test.Where+"” stage.")
			return
		}
	}
	for _, test := range tests {
		if test.Bad {
			issue.Facts = append(issue.Facts, "Stability test, "+moment(test.From)+": "+strings.ToLower(test.Title[:1])+test.Title[1:]+".")
			return
		}
	}
	if len(tests) == 0 {
		issue.Steps = append(issue.Steps, "Run the test in Hardware, Stability. It shows whether the computer makes mistakes under load.")
	}
}

// occurrences counts events, not entries: the system records a Blue Screen twice.
func occurrences(found []events.Event) []int64 {
	var times []int64
	var previous time.Time
	for _, event := range found {
		if event.Type == events.BlueScreen && !previous.IsZero() && event.Time.Sub(previous) < sameCrash {
			continue
		}
		previous = event.Time
		times = append(times, event.Time.UnixMilli())
	}
	slices.Reverse(times)
	return times
}

func fieldsOf(event events.Event) []events.Field {
	if len(event.Raw) > 0 {
		return event.Raw
	}
	return []events.Field{{Name: "Entry", Value: strings.TrimSpace(event.Title + " " + event.Detail)}}
}

// complete makes sure that the window always gets lists and that the strongest lead comes first.
func (issue Issue) complete() Issue {
	order := map[Strength]int{Strong: 0, Possible: 1, Weak: 2}
	slices.SortStableFunc(issue.Causes, func(a, b Cause) int { return cmp.Compare(order[a.Strength], order[b.Strength]) })
	issue.Facts = append([]string{}, issue.Facts...)
	issue.Causes = append([]Cause{}, issue.Causes...)
	issue.Steps = append([]string{}, issue.Steps...)
	issue.Records = append([]Record{}, issue.Records...)
	return issue
}
