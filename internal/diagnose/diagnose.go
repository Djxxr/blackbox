// Package diagnose zamienia wpisy z dziennika i pomiary na kłopoty opisane zwykłym językiem.
//
// Obowiązuje jedna zasada: Facts to wyłącznie to, co zapisał system albo zmierzył Blackbox.
// Każde wyjaśnienie, nawet bardzo prawdopodobne, trafia do Causes razem z siłą poszlaki i powodem.
package diagnose

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/events"
	"blackbox/internal/sensors"
	"blackbox/internal/slow"
)

type Weight string

const (
	Serious Weight = "serious" // grozi utratą danych albo wraca i przerywa pracę
	Notable Weight = "notable" // warto się przyjrzeć
	Minor   Weight = "minor"   // dobrze wiedzieć
)

type Area string

const (
	Shutdowns Area = "shutdowns"
	Programs  Area = "programs"
	Freezes   Area = "freezes"
	Hardware  Area = "hardware"
	Updates   Area = "updates"
)

// Areas w kolejności, w jakiej pokazuje je okno.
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

// Part to miejsce na schemacie komputera, przy którym okno pokazuje kłopot.
type Part string

const (
	CPU    Part = "cpu"
	RAM    Part = "ram"
	GPU    Part = "gpu"
	Disk   Part = "disk"
	Power  Part = "power"
	Board  Part = "board" // sprzęt, ale nie wiadomo który
	System Part = "system"
)

// Strength mówi, jak mocna jest poszlaka. Pewności nie ma na tej liście celowo.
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

// Record to jeden surowy wpis, dla kogoś, kto chce zajrzeć głębiej.
type Record struct {
	Time   time.Time      `json:"time"`
	Source string         `json:"source"`
	Fields []events.Field `json:"fields"`
}

// Issue to jeden kłopot, choćby zdarzył się wiele razy.
type Issue struct {
	ID      string   `json:"id"`
	Area    Area     `json:"area"`
	Part    Part     `json:"part"`
	Weight  Weight   `json:"weight"`
	Title   string   `json:"title"`
	Meaning string   `json:"meaning"`
	Count   int      `json:"count"`
	Times   []int64  `json:"times"` // od najnowszego, najwyżej kilkaset
	Until   int64    `json:"until"` // koniec najnowszego, dla zacięć
	Facts   []string `json:"facts"`
	Causes  []Cause  `json:"causes"`
	Steps   []string `json:"steps"`
	Unknown string   `json:"unknown"` // czego z tych danych nie da się ustalić
	Records []Record `json:"records"`
	Onset   *Onset   `json:"onset,omitempty"` // nil, gdy nie widać wyraźnego początku
}

// Change to coś, co zmieniło się w systemie i mogło mieć związek z kłopotem.
type Change struct {
	Time   time.Time
	Title  string
	Detail string
}

// Reading to pomiary z ostatniej minuty przed zdarzeniem.
type Reading struct {
	Last                time.Time // ostatni pomiar przed zdarzeniem
	CPU, Mem, Disk, GPU int       // promile, a -1 to brak pomiaru
	GPUTemp             int
	Lag                 int // największe spóźnienie pomiaru w milisekundach
	Front               string
	Sensors             []sensors.Reading
}

// Test to celowe obciążenie komputera testem stabilności.
type Test struct {
	From, To time.Time
	Where    string // etap, na którym się skończył
	Bad      bool
	Title    string
}

// Evidence to wszystko, na czym wolno oprzeć wyjaśnienie.
type Evidence struct {
	Windows  bool
	Events   []events.Event
	Episodes []slow.Episode
	Heat     []sensors.Hot
	Changes  []Change
	Deep     *deep.Report // nil, gdy nikt nie robił Deep scan
	Tests    []Test
	// Known to początek dziennika, a Recorded początek nagrań. Wcześniej brak kłopotu niczego nie dowodzi.
	Known, Recorded time.Time
	Now             time.Time
	Earlier         []events.Event                               // starsze niż badany okres, do szukania początku
	Before          func(earliest, at time.Time) (Reading, bool) // ostatnia minuta pomiarów z tego przedziału
}

const (
	sameCrash  = 15 * time.Minute // tak daleko od siebie system potrafi zapisać dwa wpisy o jednej awarii
	mostRecord = 20
	mostTimes  = 200
)

// group zbiera wystąpienia jednego kłopotu, od najstarszego.
type group struct {
	events   []events.Event
	episodes []slow.Episode
}

// Issues zwraca kłopoty od najważniejszego, a równie ważne od najnowszego.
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
		if key, worth := episodeKey(episode); worth {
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
	issues = append(issues, heat(evidence.Heat)...)
	issues = append(issues, diskHealth(evidence.Deep)...)
	order := map[Weight]int{Serious: 0, Notable: 1, Minor: 2}
	slices.SortFunc(issues, func(a, b Issue) int {
		return cmp.Or(cmp.Compare(order[a.Weight], order[b.Weight]), cmp.Compare(b.Times[0], a.Times[0]), cmp.Compare(a.ID, b.ID))
	})
	return issues
}

// echo rozpoznaje wpis o nagłym wyłączeniu, który tylko powtarza niebieski ekran sprzed chwili.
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

// keyOf decyduje, które zdarzenia to ten sam kłopot. Klucz jest też stałym adresem kłopotu w oknie.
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

// tested łączy awarię z testem stabilności: albo stała się w jego trakcie, albo jego wynik coś o niej mówi.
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

// occurrences liczy zdarzenia, a nie wpisy: niebieski ekran system zapisuje dwa razy.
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

// complete pilnuje, żeby okno zawsze dostało listy, a najmocniejsza poszlaka była pierwsza.
func (issue Issue) complete() Issue {
	order := map[Strength]int{Strong: 0, Possible: 1, Weak: 2}
	slices.SortStableFunc(issue.Causes, func(a, b Cause) int { return cmp.Compare(order[a.Strength], order[b.Strength]) })
	issue.Facts = append([]string{}, issue.Facts...)
	issue.Causes = append([]Cause{}, issue.Causes...)
	issue.Steps = append([]string{}, issue.Steps...)
	issue.Records = append([]Record{}, issue.Records...)
	return issue
}
