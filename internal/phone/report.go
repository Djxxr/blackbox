package phone

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Report is what was read from one phone.
type Report struct {
	At       time.Time `json:"at"`
	Name     string    `json:"name"`
	Android  string    `json:"android"`
	Patch    string    `json:"patch"`  // date of the security update
	Uptime   int64     `json:"uptime"` // seconds
	Started  string    `json:"started"`
	Battery  Battery   `json:"battery"`
	Free     int64     `json:"free"` // bytes
	Total    int64     `json:"total"`
	Hot      int       `json:"hot"` // the phone's own scale: 0 is fine, 3 and more means slowing down
	Troubles []Trouble `json:"troubles"`
	Killed   int       `json:"killed"` // how many times the system closed something to free RAM
	Findings []Finding `json:"findings"`
	Silent   []string  `json:"silent"` // what this phone didn't want to tell
}

// Battery uses -1 for what the phone doesn't say.
type Battery struct {
	Level       int     `json:"level"`
	Temperature float64 `json:"temperature"`
	Voltage     float64 `json:"voltage"`
	Health      string  `json:"health"`
	Designed    int     `json:"designed"` // mAh
	Learned     int     `json:"learned"`  // mAh the phone has recently measured
}

// Trouble is one app and one kind of trouble with it.
type Trouble struct {
	App     string   `json:"app"`
	Version string   `json:"version"`
	Kind    string   `json:"kind"` // "crash", "native", "stuck" or "system"
	Title   string   `json:"title"`
	Meaning string   `json:"meaning"`
	Count   int      `json:"count"`
	Last    int64    `json:"last"`
	First   int64    `json:"first"`
	Reason  string   `json:"reason"` // in the phone's own words
	Step    string   `json:"step"`
	Lines   []string `json:"lines"`
}

// Finding is one sentence about the phone as a whole.
type Finding struct {
	Tone string `json:"tone"` // "bad", "warn" or "good"
	Text string `json:"text"`
}

const (
	stampLayout  = "2006-01-02 15:04:05"
	mostTroubles = 40
	mostLines    = 12
	wornBattery  = 80 // percent of the designed capacity from which makers advise replacing
	littleSpace  = 10 // percent
	oldPatch     = 365 * 24 * time.Hour
	hotFrom      = 3
)

var (
	propertyLine = regexp.MustCompile(`(?m)^\[([^\]]+)\]: \[([^\]]*)\]`)
	numberLine   = regexp.MustCompile(`(?m)^\s*([A-Za-z ]+): (-?\d+)\s*$`)
	capacityLine = regexp.MustCompile(`(?m)^\s*(Estimated|Last learned) battery capacity: ([\d.]+)`)
	heatLine     = regexp.MustCompile(`Thermal Status: (\d+)`)
	entryLine    = regexp.MustCompile(`(?m)^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d) (data_app_crash|data_app_native_crash|data_app_anr|system_server_crash|system_app_crash)\b.*$`)
	exitHead     = regexp.MustCompile(`ApplicationExitInfo #?\d*:`)
	exitStamp    = regexp.MustCompile(`timestamp=(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d)`)
	exitReason   = regexp.MustCompile(`process=(\S+) reason=(\d+)`)
	exitText     = regexp.MustCompile(`(?m)description=(.*?)(?: state=.*)?$`)
	packageLine  = regexp.MustCompile(`(?m)^Package: (\S+)(?: v\d+)?(?: \(([^)]*)\))?`)
	processLine  = regexp.MustCompile(`(?m)^Process: (\S+)`)
	subjectLine  = regexp.MustCompile(`(?m)^Subject: (.+)$`)
	errorLine    = regexp.MustCompile(`(?m)^(?:Caused by: )?((?:[a-zA-Z_$][\w$]*\.)+[A-Z][\w$]*(?:Exception|Error|Throwable|Killed)\b.*|[a-z.]+\.[A-Z]\w+: .+)$`)
	signalLine   = regexp.MustCompile(`(?m)^(?:signal \d+ \(\w+\).*|Abort message: .*)$`)
)

func integer(text string) int {
	value, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return -1
	}
	return value
}

// understand turns the answers of a phone into a report. The clock of the phone is compared with the computer's, because the times come from the phone.
func understand(answers map[string]string, now time.Time) Report {
	properties := map[string]string{}
	for _, match := range propertyLine.FindAllStringSubmatch(answers["properties"], -1) {
		properties[match[1]] = match[2]
	}
	report := Report{
		At: now, Android: properties["ro.build.version.release"], Patch: properties["ro.build.version.security_patch"],
		Started: cmp.Or(properties["sys.boot.reason"], properties["ro.boot.bootreason"]), Troubles: []Trouble{}, Findings: []Finding{}, Silent: []string{}, Hot: -1,
	}
	maker, model := properties["ro.product.manufacturer"], cmp.Or(properties["ro.product.marketname"], properties["ro.product.model"])
	if maker != "" && !strings.HasPrefix(strings.ToLower(model), strings.ToLower(maker)) {
		model = strings.ToUpper(maker[:1]) + maker[1:] + " " + model
	}
	report.Name = strings.TrimSpace(model)
	if seconds, _, ok := strings.Cut(answers["uptime"], "."); ok {
		report.Uptime = int64(max(0, integer(seconds)))
	}
	report.Battery = battery(answers["battery"], answers["capacity"])
	if lines := strings.Split(strings.TrimSpace(answers["space"]), "\n"); len(lines) >= 2 {
		if fields := strings.Fields(lines[len(lines)-1]); len(fields) >= 4 {
			if total, free := integer(fields[1]), integer(fields[3]); total > 0 && free >= 0 {
				report.Total, report.Free = int64(total)<<10, int64(free)<<10
			}
		}
	}
	if match := heatLine.FindStringSubmatch(answers["heat"]); match != nil {
		report.Hot = integer(match[1])
	}
	zone := time.FixedZone("phone", 0)
	if name := properties["persist.sys.timezone"]; name != "" {
		if found, err := time.LoadLocation(name); err == nil {
			zone = found
		} else {
			zone = time.Local
		}
	} else {
		zone = time.Local
	}
	group := map[string]*Trouble{}
	add := func(one Trouble) {
		key := one.Kind + " " + one.App
		known := group[key]
		if known == nil {
			one.Count, one.First = 1, one.Last
			group[key] = &one
			return
		}
		known.Count++
		known.First = min(known.First, one.Last)
		if one.Last > known.Last {
			known.Last, known.Reason, known.Lines, known.Version = one.Last, cmp.Or(one.Reason, known.Reason), one.Lines, cmp.Or(one.Version, known.Version)
		}
	}
	seen := map[string]bool{} // the same crash is written down in two places
	for _, name := range []string{"crashes", "natives", "stuck", "system"} {
		for _, one := range dropped(answers[name], zone) {
			seen[fmt.Sprint(one.Kind, one.App, one.Last/60_000)] = true
			add(one)
		}
	}
	exits, killed := left(answers["exits"], zone)
	report.Killed = killed
	for _, one := range exits {
		minute := one.Last / 60_000
		if !seen[fmt.Sprint(one.Kind, one.App, minute)] && !seen[fmt.Sprint(one.Kind, one.App, minute+1)] && !seen[fmt.Sprint(one.Kind, one.App, minute-1)] {
			add(one)
		}
	}
	for _, one := range group {
		explain(one)
		report.Troubles = append(report.Troubles, *one)
	}
	slices.SortFunc(report.Troubles, func(a, b Trouble) int { return cmp.Or(cmp.Compare(b.Last, a.Last), cmp.Compare(a.App, b.App)) })
	report.Troubles = report.Troubles[:min(len(report.Troubles), mostTroubles)]
	if answers["exits"] == "" && answers["crashes"] == "" {
		report.Silent = append(report.Silent, "crashes of apps")
	}
	if report.Battery.Learned <= 0 {
		report.Silent = append(report.Silent, "how worn the battery is")
	}
	report.judge(now)
	return report
}

func battery(state, capacity string) Battery {
	values := map[string]int{}
	for _, match := range numberLine.FindAllStringSubmatch(state, -1) {
		values[strings.TrimSpace(match[1])] = integer(match[2])
	}
	get := func(name string) int {
		if value, ok := values[name]; ok {
			return value
		}
		return -1
	}
	result := Battery{Level: get("level"), Temperature: -1, Voltage: -1, Designed: -1, Learned: -1}
	if heat := get("temperature"); heat > 0 {
		result.Temperature = float64(heat) / 10
	}
	if voltage := get("voltage"); voltage > 1000 {
		result.Voltage = float64(voltage) / 1000
	}
	result.Health = map[int]string{2: "good", 3: "overheated", 4: "dead", 5: "over voltage", 6: "failing", 7: "cold"}[get("health")]
	for _, match := range capacityLine.FindAllStringSubmatch(capacity, -1) {
		value, _ := strconv.ParseFloat(match[2], 64)
		if value < 500 || value > 30_000 { // some phones write nonsense here
			continue
		}
		if match[1] == "Estimated" {
			result.Designed = int(value)
		} else {
			result.Learned = int(value)
		}
	}
	return result
}

// dropped reads crash records from the system's DropBox.
func dropped(text string, zone *time.Location) []Trouble {
	var found []Trouble
	places := entryLine.FindAllStringSubmatchIndex(text, -1)
	for i, place := range places {
		end := len(text)
		if i+1 < len(places) {
			end = places[i+1][0]
		}
		at, err := time.ParseInLocation(stampLayout, text[place[2]:place[3]], zone)
		if err != nil {
			continue
		}
		body := text[place[1]:end]
		one := Trouble{Last: at.UnixMilli(), Kind: map[string]string{"data_app_crash": "crash", "system_app_crash": "crash", "data_app_native_crash": "native", "data_app_anr": "stuck", "system_server_crash": "system"}[text[place[4]:place[5]]]}
		if match := packageLine.FindStringSubmatch(body); match != nil {
			one.App, one.Version = match[1], match[2]
		} else if match := processLine.FindStringSubmatch(body); match != nil {
			one.App, _, _ = strings.Cut(match[1], ":")
		}
		if one.App == "" {
			if one.Kind != "system" {
				continue
			}
			one.App = "system_server"
		}
		for _, pattern := range []*regexp.Regexp{subjectLine, signalLine, errorLine} {
			if match := pattern.FindStringSubmatch(body); match != nil {
				one.Reason = strings.TrimSpace(match[len(match)-1])
				break
			}
		}
		start := strings.Index(body, one.Reason)
		if one.Reason == "" || start < 0 {
			start = 0
		}
		for line := range strings.Lines(body[start:]) {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "====") {
				if one.Lines = append(one.Lines, line); len(one.Lines) == mostLines {
					break
				}
			}
		}
		found = append(found, one)
	}
	return found
}

// left reads why apps ended, and counts those closed for lack of RAM.
func left(text string, zone *time.Location) (found []Trouble, killed int) {
	const lowMemory, crash, native, stuck = 3, 4, 5, 6
	for _, part := range exitHead.Split(text, -1) {
		stamp, reason := exitStamp.FindStringSubmatch(part), exitReason.FindStringSubmatch(part)
		if stamp == nil || reason == nil {
			continue
		}
		at, err := time.ParseInLocation(stampLayout, stamp[1], zone)
		if err != nil {
			continue
		}
		app, _, _ := strings.Cut(reason[1], ":")
		one := Trouble{App: app, Last: at.UnixMilli()}
		switch integer(reason[2]) {
		case lowMemory:
			killed++
			continue
		case crash:
			one.Kind = "crash"
		case native:
			one.Kind = "native"
		case stuck:
			one.Kind = "stuck"
		default:
			continue
		}
		if match := exitText.FindStringSubmatch(part); match != nil && match[1] != "null" && match[1] != "crash" && match[1] != "native crash" {
			one.Reason = strings.TrimSpace(match[1])
		}
		found = append(found, one)
	}
	return found, killed
}

func explain(one *Trouble) {
	update := "Update the app. If that doesn't help, clear its cache in the phone's settings, and as a last step install it again."
	switch one.Kind {
	case "crash":
		one.Title, one.Meaning, one.Step = "App crash", "The app hit an error it couldn't handle and closed. The rest of the phone kept working.", update
		switch {
		case strings.Contains(one.Reason, "OutOfMemoryError"):
			one.Meaning = "The app used up all the memory Android allows a single app and closed."
		case strings.Contains(one.Reason, "SecurityException"):
			one.Meaning = "The app tried to do something the phone didn't allow it to, and closed."
			one.Step = "Check the app's permissions in the phone's settings, then update the app."
		case strings.Contains(one.Reason, "SQLite"):
			one.Meaning = "The app stumbled over its own saved data and closed."
			one.Step = "Check that the phone has free space. If the app keeps crashing, clearing its data helps, but that also removes what it keeps only on the phone."
		}
	case "native":
		one.Title, one.Meaning, one.Step = "App crash deep in the system", "The app crashed in the part that works directly with the hardware, such as graphics or video.", update
	case "stuck":
		one.Title, one.Meaning, one.Step = "App stopped responding", "The app didn't react for several seconds, so Android offered to close it. It was usually waiting for storage, the network or the processor.", "Check free space and whether the phone was hot then. If it's always the same app, update it."
	case "system":
		one.Title, one.Meaning, one.Step = "Crash of Android itself", "The main part of the system crashed. The phone usually shows its start screen for a moment then.", "Install system updates. If it keeps coming back, think back to the last app you installed before the first time."
	}
}

func (r *Report) judge(now time.Time) {
	add := func(tone, format string, values ...any) {
		r.Findings = append(r.Findings, Finding{tone, fmt.Sprintf(format, values...)})
	}
	if b := r.Battery; b.Designed > 0 && b.Learned > 0 {
		percent := min(100, b.Learned*100/b.Designed)
		if percent < wornBattery {
			add("warn", "The battery holds about %d%% of its original capacity (%d of %d mAh). Below %d%%, a replacement makes a clear difference.", percent, b.Learned, b.Designed, wornBattery)
		} else {
			add("good", "The battery holds about %d%% of its original capacity (%d of %d mAh).", percent, b.Learned, b.Designed)
		}
	}
	switch r.Battery.Health {
	case "dead", "failing":
		add("bad", "The phone itself reports that the battery is failing.")
	case "overheated":
		add("bad", "The phone reports that the battery is too hot. Take it off the charger and let it cool down.")
	}
	if r.Hot >= hotFrom {
		add("warn", "The phone is hot and slows itself down right now.")
	}
	if r.Total > 0 {
		if percent := r.Free * 100 / r.Total; percent < littleSpace {
			add("warn", "Only %d%% of the storage is free. Android slows down and apps start to fail when it runs out.", percent)
		}
	}
	if patch, err := time.Parse("2006-01-02", r.Patch); err == nil && now.Sub(patch) > oldPatch {
		add("warn", "The last security update is more than a year old. Look for a system update in the phone's settings.")
	}
	started := strings.ToLower(r.Started)
	if strings.Contains(started, "panic") || strings.Contains(started, "watchdog") {
		add("bad", "The phone's last start came after a crash of the system (%s).", r.Started)
	}
}
