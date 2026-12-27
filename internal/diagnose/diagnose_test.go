package diagnose

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/events"
	"blackbox/internal/slow"
)

var evening = time.Date(2026, 12, 22, 21, 0, 0, 0, time.Local)

func only(t *testing.T, evidence Evidence) Issue {
	t.Helper()
	issues := Issues(evidence)
	if len(issues) != 1 {
		t.Fatalf("there should be one issue, there are %d: %+v", len(issues), issues)
	}
	return issues[0]
}

func strengthOf(issue Issue, text string) Strength {
	for _, cause := range issue.Causes {
		if strings.Contains(cause.Text, text) {
			return cause.Strength
		}
	}
	return ""
}

func measured(reading Reading) func(time.Time, time.Time) (Reading, bool) {
	return func(time.Time, time.Time) (Reading, bool) { return reading, true }
}

func powerLossAt(at time.Time) events.Event {
	return events.Event{Time: at, Kind: events.Power, Type: events.PowerLoss, Title: "power-off"}
}

// Every rule must give a full set: description, facts, limits of knowledge and steps, and the window can't get null instead of a list.
func TestEveryRuleExplainsItself(t *testing.T) {
	for kind := range rules {
		issue := only(t, Evidence{Windows: true, Events: []events.Event{{Time: evening, Type: kind, Program: "game.exe", Code: "0x1"}}})
		if issue.Title == "" || issue.Part == "" || issue.Meaning == "" || issue.Unknown == "" || len(issue.Facts) == 0 || len(issue.Steps) == 0 || len(issue.Records) != 1 {
			t.Errorf("%s: incomplete description %+v", kind, issue)
		}
		for _, cause := range issue.Causes {
			if cause.Why == "" || Strengths[cause.Strength] == "" {
				t.Errorf("%s: a cause without a reason %+v", kind, cause)
			}
		}
		if content, _ := json.Marshal(issue); strings.Contains(string(content), "null") {
			t.Errorf("%s: %s", kind, content)
		}
	}
	for _, reason := range []slow.Reason{slow.CPU, slow.Memory, slow.Disk, slow.Lag} {
		issue := only(t, Evidence{Episodes: []slow.Episode{{From: evening.UnixMilli(), To: evening.UnixMilli() + 90_000, Reason: reason}}})
		if content, _ := json.Marshal(issue); issue.Unknown == "" || strings.Contains(string(content), "null") {
			t.Errorf("%s: %s", reason, content)
		}
	}
}

func TestPowerLossWithoutEvidenceNamesNoStrongCause(t *testing.T) {
	issue := only(t, Evidence{Events: []events.Event{powerLossAt(evening)}})
	for _, cause := range issue.Causes {
		if cause.Strength == Strong {
			t.Fatalf("nothing points to it: %+v", cause)
		}
	}
	held := powerLossAt(evening)
	held.Raw = []events.Field{{Name: "PowerButtonTimestamp", Value: "134110000000000000"}}
	if issue := only(t, Evidence{Events: []events.Event{held}}); strengthOf(issue, "A hang") != Strong {
		t.Fatalf("%+v", issue.Causes)
	}
}

// The sample from before a sudden power-off lies between two boots, not right before the entry.
func TestPowerLossLooksAtTheSessionThatEnded(t *testing.T) {
	before, after := evening.Add(-5*time.Hour), evening.Add(-10*time.Second)
	var earliest, latest time.Time
	only(t, Evidence{
		Events: []events.Event{{Time: before, Type: events.Started}, {Time: after, Type: events.Started}, powerLossAt(evening)},
		Before: func(from, at time.Time) (Reading, bool) { earliest, latest = from, at; return Reading{}, false },
	})
	if !earliest.Equal(before) || !latest.Equal(after) {
		t.Fatalf("%s %s", earliest, latest)
	}
}

func TestPowerLossIsJoinedWithHardwareError(t *testing.T) {
	hardware := events.Event{Time: evening.Add(8 * time.Second), Kind: events.Hardware, Type: events.HardwareError}
	for _, issue := range Issues(Evidence{Events: []events.Event{powerLossAt(evening), hardware}}) {
		if issue.Area == Shutdowns && (issue.Causes[0].Strength != Strong || strengthOf(issue, "Hardware") != Strong || strengthOf(issue, "A power cut") != Weak) {
			t.Fatalf("%+v", issue.Causes)
		}
	}
	hardware.Time = evening.Add(24 * time.Hour)
	for _, issue := range Issues(Evidence{Events: []events.Event{powerLossAt(evening), hardware}}) {
		if issue.Area == Shutdowns && strengthOf(issue, "Hardware") != "" {
			t.Fatal("an entry from another day has nothing to do with it")
		}
	}
}

func TestBlueScreenIsCountedOnce(t *testing.T) {
	blue := func(at time.Time) events.Event {
		return events.Event{Time: at, Kind: events.Power, Type: events.BlueScreen, Code: "0x116"}
	}
	issue := only(t, Evidence{Events: []events.Event{
		blue(evening), powerLossAt(evening.Add(5 * time.Second)), blue(evening.Add(time.Minute)), blue(evening.Add(48 * time.Hour)),
	}})
	if issue.Count != 2 || !strings.Contains(issue.Title, "VIDEO_TDR_FAILURE") || strengthOf(issue, "GPU") != Strong {
		t.Fatalf("%+v", issue)
	}
	unknown := blue(evening)
	unknown.Code = "0xdead"
	if issue := only(t, Evidence{Events: []events.Event{unknown}}); len(issue.Causes) != 0 {
		t.Fatalf("nothing is known about an unknown code: %+v", issue.Causes)
	}
}

func TestCrashesAreGroupedByProgram(t *testing.T) {
	crash := func(hours int, program, module string) events.Event {
		return events.Event{Time: evening.Add(time.Duration(hours) * time.Hour), Kind: events.Crash, Type: events.AppCrash, Program: program, Module: module, Code: "0xc0000005"}
	}
	issues := Issues(Evidence{Events: []events.Event{
		crash(0, "cs2.exe", "nvwgf2umx.dll"), crash(1, "CS2.exe", "nvwgf2umx.dll"), crash(2, "cs2.exe", "nvwgf2umx.dll"), crash(3, "Discord.exe", "ntdll.dll"),
	}})
	if len(issues) != 2 {
		t.Fatalf("%+v", issues)
	}
	game := issues[slices.IndexFunc(issues, func(issue Issue) bool { return issue.Count == 3 })]
	if strengthOf(game, "GPU driver") != Strong {
		t.Fatalf("%+v", game.Causes)
	}
	chat := issues[slices.IndexFunc(issues, func(issue Issue) bool { return issue.Count == 1 })]
	if len(chat.Causes) != 1 || chat.Causes[0].Strength != Weak {
		t.Fatalf("ntdll points to nothing: %+v", chat.Causes)
	}
}

func TestOnlyEarlierRelatedChangesAreSuspected(t *testing.T) {
	crash := events.Event{Time: evening, Type: events.AppCrash, Program: "cs2.exe", Module: "nvwgf2umx.dll"}
	change := func(hours int, detail string) Change {
		return Change{Time: evening.Add(time.Duration(hours) * time.Hour), Title: "Update", Detail: detail}
	}
	issue := only(t, Evidence{Events: []events.Event{crash}, Changes: []Change{
		change(-2, "NVIDIA - Display - 32.0.15.9144"), change(-3, "IntelliJ IDEA"), change(1, "NVIDIA later"), change(-200, "NVIDIA former"),
	}})
	index := slices.IndexFunc(issue.Causes, func(cause Cause) bool { return strings.Contains(cause.Text, "A recent") })
	if index < 0 {
		t.Fatalf("%+v", issue.Causes)
	}
	why := issue.Causes[index].Why
	if !strings.Contains(why, "9144") || strings.Contains(why, "IntelliJ") || strings.Contains(why, "later") || strings.Contains(why, "former") {
		t.Fatal(why)
	}
}

func TestShortLoadIsNotATrouble(t *testing.T) {
	short := slow.Episode{From: 0, To: 30_000, Reason: slow.CPU, Culprit: "game.exe"}
	lag := slow.Episode{From: 100_000, To: 100_000, Reason: slow.Lag, Culprit: "game.exe"}
	if issue := only(t, Evidence{Episodes: []slow.Episode{short, lag}}); issue.Area != Freezes || issue.Weight != Notable {
		t.Fatalf("%+v", issue)
	}
	choked := short
	choked.Lag = 700
	if issue := only(t, Evidence{Episodes: []slow.Episode{choked}}); issue.Weight != Notable || !strings.Contains(strings.Join(issue.Facts, " "), "0.7 s") {
		t.Fatalf("%+v", issue)
	}
	if got := Issues(Evidence{}); got == nil || len(got) != 0 {
		t.Fatal("a quiet computer should give an empty list")
	}
}

func TestMinidumpNamesTheDriverOnlyForItsOwnCrash(t *testing.T) {
	blue := events.Event{Time: evening, Type: events.BlueScreen, Code: "0x3b"}
	dump := deep.Dump{File: "122226-01.dmp", Time: evening.Add(-time.Minute), Code: "0x3b", Module: "vmaudio.sys"}
	report := func(dump deep.Dump) *deep.Report { return &deep.Report{Dumps: []deep.Dump{dump}} }
	if issue := only(t, Evidence{Events: []events.Event{blue}, Deep: report(dump)}); issue.Causes[0].Strength != Strong || !strings.Contains(issue.Causes[0].Text, "vmaudio.sys") {
		t.Fatalf("%+v", issue.Causes)
	}
	own, old, other := dump, dump, dump
	own.Module, own.Kernel = "ntoskrnl.exe", true
	old.Time = evening.AddDate(0, 0, -3)
	other.Code = "0x50"
	for _, dump := range []deep.Dump{own, old, other} {
		if issue := only(t, Evidence{Events: []events.Event{blue}, Deep: report(dump)}); issue.Causes[0].Strength == Strong {
			t.Fatalf("%+v shouldn't point to anyone: %+v", dump, issue.Causes)
		}
	}
}

func TestSmartWarningBecomesAnIssue(t *testing.T) {
	wear := int64(95)
	report := &deep.Report{Time: evening, Disks: []deep.Disk{{Name: "Healthy", Healthy: true}, {Name: "Old", Healthy: true, Status: "Healthy", Wear: &wear}}}
	if issue := only(t, Evidence{Deep: report}); issue.Part != Disk || issue.Weight != Serious || !strings.Contains(issue.Title, "Old") {
		t.Fatalf("%+v", issue)
	}
}

func TestReportHidesNames(t *testing.T) {
	issue := only(t, Evidence{Before: measured(Reading{Last: evening, GPU: -1}), Events: []events.Event{{
		Time: evening, Type: events.AppCrash, Program: "game.exe", Source: "Application Error, event 1000",
		Raw: []events.Field{{Name: "AppPath", Value: `C:\Users\Jan\Jan\game.exe on PC-JOHN`}, {Name: "Description", Value: "January game"}},
	}}})
	text := Report(issue, evening.AddDate(0, 0, -7), "Windows 25H2", `C:\Users\jan`, "PC-JOHN")
	if strings.Contains(text, `\Jan`) || strings.Contains(text, "PC-JOHN") || !strings.Contains(text, "January") || !strings.Contains(text, "leads") {
		t.Fatal(text)
	}
}

func TestWindowsOwnSuspectIsNotBlamedBlindly(t *testing.T) {
	explained := func(driver string) Issue {
		return only(t, Evidence{Windows: true, Events: []events.Event{
			{Time: evening, Kind: events.Power, Type: events.BlueScreen, Code: "0x3b"},
			{Time: evening, Kind: events.Power, Type: events.Suspect, Module: driver},
		}})
	}
	if issue := explained("Ntfs.sys"); strengthOf(issue, "A disk, RAM") != Possible || strengthOf(issue, "Driver Ntfs") != "" {
		t.Errorf("%+v", issue.Causes)
	}
	if issue := explained("ntoskrnl.exe"); strengthOf(issue, "ntoskrnl") != "" {
		t.Errorf("%+v", issue.Causes)
	}
	if issue := explained("rzdriver.sys"); strengthOf(issue, "Driver rzdriver.sys") != Strong {
		t.Errorf("%+v", issue.Causes)
	}
}

func TestStabilityTestIsMentioned(t *testing.T) {
	at := evening
	crash := []events.Event{{Time: at, Type: events.BlueScreen, Kind: events.Power, Code: "0x3b", Title: "Blue Screen"}}
	during := Issues(Evidence{Events: crash, Tests: []Test{{From: at.Add(-10 * time.Minute), To: at.Add(-time.Minute), Where: "RAM", Bad: true, Title: "The computer didn't survive the test"}}})
	if !slices.ContainsFunc(during[0].Facts, func(fact string) bool {
		return strings.Contains(fact, "during the stability test") && strings.Contains(fact, "RAM")
	}) {
		t.Errorf("%q", during[0].Facts)
	}
	never := Issues(Evidence{Events: crash})
	if !slices.ContainsFunc(never[0].Steps, func(step string) bool { return strings.Contains(step, "Stability") }) {
		t.Errorf("%q", never[0].Steps)
	}
}
