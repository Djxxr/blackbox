package boots

import (
	"math/rand/v2"
	"testing"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/record"
)

const second = 1000

func samples(from int64, cpu ...uint16) []record.Sample {
	var list []record.Sample
	for i, share := range cpu {
		sample := record.Sample{Time: from + int64(i)*2*second, CPU: share}
		if share > 500 {
			sample.Procs = []record.Proc{{Name: "Teams.exe", CPU: share - 100, Disk: 51200}, {Name: "small.exe", CPU: 3}}
		}
		list = append(list, sample)
	}
	return list
}

func TestSettling(t *testing.T) {
	calm := []uint16{100, 90, 80, 70, 60, 50}
	settled, busy := Settle(1000*second, samples(1010*second, append([]uint16{900, 900, 900, 100, 900}, calm...)...))
	if settled != 20*second || len(busy) != 1 || busy[0].Name != "Teams.exe" || busy[0].CPU != 4800 || busy[0].Disk != 300 { // the first sample has nothing before it
		t.Fatal(settled, busy)
	}
	if settled, _ := Settle(1000*second, samples(1005*second, calm...)); settled != 5*second {
		t.Error("a calm computer", settled)
	}
	always := make([]uint16, 200)
	for i := range always {
		always[i] = 800
	}
	for name, one := range map[string][]record.Sample{
		"too late": samples(1070*second, calm...), "nothing": nil, "still busy": samples(1010*second, 900, 900), "a game right away": samples(1010*second, always...),
		"a hole": append(samples(1010*second, 900), samples(1050*second, calm...)...),
	} {
		if settled, busy := Settle(1000*second, one); settled != 0 || busy != nil {
			t.Errorf("%s: %d %v", name, settled, busy)
		}
	}
}

func boot(day int, total int64, slow ...deep.Slow) Boot {
	return Boot{Start: Start{At: now.AddDate(0, 0, day).UnixMilli(), Kind: Full}, Total: total * second, Slow: slow}
}

var now = time.Date(2026, 12, 27, 20, 0, 0, 0, time.UTC)

func TestSlowerSinceADay(t *testing.T) {
	teams, sync := deep.Slow{Kind: "program", Name: "Teams", Took: 9000}, deep.Slow{Kind: "service", Name: "Sync", Took: 2000}
	list := []Boot{boot(-20, 31, sync), boot(-18, 29, sync), boot(-15, 33, sync), boot(-12, 30, sync), boot(-10, 55, sync), boot(-8, 30, sync), // one bad day isn't a trend
		boot(-5, 44, teams, sync), boot(-3, 46, sync, teams), boot(-2, 43, teams), boot(-1, 45, teams, sync)}
	trend := Slower(list, now)
	if trend == nil || trend.Since != list[6].At || trend.Before != 31000 || trend.After != 45000 || trend.Counts != [2]int{6, 4} || len(trend.Times) != 4 {
		t.Fatalf("%+v", trend)
	}
	if len(trend.Grown) != 1 || trend.Grown[0].Name != "Teams" || !trend.Grown[0].New || trend.Grown[0].After != 9000 {
		t.Errorf("%+v", trend.Grown)
	}
	for name, other := range map[string][]Boot{
		"back to normal": append(list[:len(list):len(list)], boot(0, 30), boot(0, 31), boot(0, 30), boot(0, 30)),
		"too few":        list[4:9],
		"a small rise":   {boot(-9, 30), boot(-8, 30), boot(-7, 31), boot(-6, 30), boot(-4, 33), boot(-3, 33), boot(-2, 34), boot(-1, 34)},
		"a wide spread":  {boot(-9, 30), boot(-8, 60), boot(-7, 31), boot(-6, 55), boot(-5, 28), boot(-3, 50), boot(-2, 38), boot(-1, 52)},
		"nothing":        nil,
	} {
		if trend := Slower(other, now); trend != nil {
			t.Errorf("%s: %+v", name, trend)
		}
	}
	for i := range list[6:] { // starts after an update don't count
		list[6+i].Update = true
	}
	if Slower(list, now) != nil {
		t.Error("installing an update looks like a slowdown")
	}
}

func TestFastStartupIsNotComparedWithAFullOne(t *testing.T) {
	var list []Boot
	for i := range 6 {
		one := boot(-20+i, 12)
		one.Kind = Fast
		list = append(list, one)
	}
	for i := range 4 {
		list = append(list, boot(-5+i, 40))
	}
	if trend := Slower(list, now); trend != nil {
		t.Errorf("%+v", trend)
	}
}

func TestBusyProgramAfterSigningIn(t *testing.T) {
	var list []Boot
	for i := range 9 {
		one := Boot{Start: Start{At: now.AddDate(0, 0, i-10).UnixMilli(), Kind: Other}, Settled: 12 * second, Busy: []Busy{{"explorer.exe", 900, 40}}}
		if i >= 5 {
			one.Settled, one.Busy = 41*second, []Busy{{"Updater.exe", 800, 2100}, {"explorer.exe", 1000, 60}}
		}
		list = append(list, one)
	}
	trend := Slower(list, now)
	if trend == nil || trend.Metric != After || trend.Kind != Other || len(trend.Grown) != 1 || trend.Grown[0].Name != "Updater.exe" || trend.Grown[0].Disk != 2100 {
		t.Fatalf("%+v", trend)
	}
}

func TestBothMeasurementsAreOneStart(t *testing.T) {
	at := time.Now().Add(-time.Hour).UnixMilli()
	list, changed := Add(nil, Boot{Start: Start{At: at, Kind: Other, SignIn: at}, Settled: 9000})
	if !changed || len(list) != 1 {
		t.Fatal(list)
	}
	list, _ = Add(list, From([]deep.BootRun{{Time: time.UnixMilli(at - 15000), Total: 21000, Desktop: 9000}})...)
	if len(list) != 1 || list[0].Total != 21000 || list[0].Settled != 9000 || list[0].Kind != Fast {
		t.Fatalf("%+v", list)
	}
	if _, changed = Add(list, list...); changed {
		t.Error("the same facts changed something")
	}
	if list, _ = Add(list, Boot{Start: Start{At: at - int64(keepFor/time.Millisecond) - 1}}, Boot{Start: Start{At: at + 3600*second, Kind: Full}}); len(list) != 2 {
		t.Errorf("%+v", list)
	}
}

func TestWindowsLog(t *testing.T) {
	entry := func(provider, at, data string) string {
		return `<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='` + provider + `'/><TimeCreated SystemTime='` + at + `'/></System><EventData>` + data + `</EventData></Event>`
	}
	const boot, general, winlogon = "Microsoft-Windows-Kernel-Boot", "Microsoft-Windows-Kernel-General", "Microsoft-Windows-Winlogon"
	kind := func(value string) string { return `<Data Name='BootType'>` + value + `</Data>` }
	starts := parseStarts([]byte(entry(winlogon, "2026-12-27T08:00:40Z", "") + entry(boot, "2026-12-27T08:00:01Z", kind("1")) + // from the newest
		entry(boot, "2026-12-26T21:00:00Z", kind("2")) + // waking up isn't a start
		entry(winlogon, "2026-12-26T18:00:00Z", "") + // Windows 11 without an entry about Fast Startup
		entry(winlogon, "2026-12-26T08:01:00Z", "") + entry(boot, "2026-12-26T08:00:02Z", kind("0")) + entry(general, "2026-12-26T08:00:01Z", "")))
	if len(starts) != 3 || starts[0].Kind != Full || starts[0].SignIn-starts[0].At != 59*second || starts[1].Kind != Other || starts[1].SignIn != starts[1].At || starts[2].Kind != Fast || starts[2].SignIn-starts[2].At != 39*second {
		t.Fatalf("%+v", starts)
	}
}

// Many starts with ordinary noise: a real step is found on the right day, and noise alone never is.
func TestNoise(t *testing.T) {
	missed := 0
	for seed := range uint64(300) {
		random := rand.New(rand.NewPCG(seed, 1))
		var list []Boot
		for i := range 24 {
			one := boot(-26+i, 0)
			one.Total = 30*second + int64(random.NormFloat64()*2500)
			if random.IntN(12) == 0 {
				one.Total += 20 * second
			}
			list = append(list, one)
		}
		if trend := Slower(list, now); trend != nil {
			t.Errorf("%d: %+v", seed, trend)
		}
		for i := 17; i < len(list); i++ {
			list[i].Total += 14 * second
		}
		if trend := Slower(list, now); trend == nil || max(trend.Since-list[17].At, list[17].At-trend.Since) > 24*3600*second {
			missed++
		}
	}
	if missed > 15 {
		t.Error("missed", missed)
	}
	t.Log("missed", missed)
}
