package network

import (
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/record"
)

const lost, unasked = record.NoAnswer, record.NotAsked

func series(from int64, count int, net record.Net) []record.Net {
	var nets []record.Net
	for i := range count {
		net.Time = from + int64(i)*5000
		nets = append(nets, net)
	}
	return nets
}

func good() record.Net {
	return record.Net{Link: record.WiFi, Router: 20, Internet: 120, DNS: unasked}
}

func TestJudgeFindsTheBrokenPart(t *testing.T) {
	base := Baseline(series(0, 50, good()))
	if base != (Base{20, 120, true}) {
		t.Fatalf("%+v", base)
	}
	for name, test := range map[string]struct {
		net  record.Net
		want Culprit
	}{
		"dobrze":              {good(), Fine},
		"zgubiony sam router": {record.Net{Link: record.WiFi, Router: lost, Internet: 130, DNS: unasked}, Fine},
		"router milczy":       {record.Net{Link: record.WiFi, Router: lost, Internet: lost, DNS: unasked}, Home},
		"wolne Wi-Fi":         {record.Net{Link: record.WiFi, Router: 1500, Internet: 1700, DNS: unasked}, Home},
		"operator":            {record.Net{Link: record.WiFi, Router: 25, Internet: lost, DNS: unasked}, Internet},
		"wolny operator":      {record.Net{Link: record.WiFi, Router: 25, Internet: 2500, DNS: unasked}, Internet},
		"DNS":                 {record.Net{Link: record.WiFi, Router: 25, Internet: 130, DNS: lost}, DNS},
		"kabel":               {record.Net{Link: record.NoLink, Router: unasked, Internet: unasked, DNS: unasked}, Unplug},
		"zamrożony komputer":  {record.Net{Link: record.WiFi, Router: lost, Internet: lost, DNS: lost, Late: true}, Computer},
	} {
		if got := base.Judge(test.net); got != test.want {
			t.Errorf("%s: %q zamiast %q", name, got, test.want)
		}
	}
}

func TestMuteRouterIsNotBlamed(t *testing.T) {
	quiet := good()
	quiet.Router = lost
	base := Baseline(series(0, 50, quiet))
	if base.Talks {
		t.Fatal("ten router nigdy nie odpowiedział")
	}
	quiet.Internet = lost
	if got := base.Judge(quiet); got != Unclear {
		t.Errorf("%q: bez odpowiedzi routera nie wolno wskazać winnego", got)
	}
}

func TestSlowLinkIsJudgedByItsOwnHabits(t *testing.T) {
	mobile := record.Net{Link: record.WiFi, Router: 30, Internet: 900, DNS: unasked}
	if base := Baseline(series(0, 50, mobile)); base.Judge(mobile) != Fine {
		t.Error("90 ms to dla tego łącza normalne")
	}
}

func TestEpisodes(t *testing.T) {
	broken := good()
	broken.Internet = lost
	nets := series(0, 60, good())
	nets[5].Internet = lost // jedna zgubiona odpowiedź to nie awaria
	nets = append(nets, series(300_000, 12, broken)...)
	nets = append(nets, series(360_000, 60, good())...)
	base := Baseline(nets)
	episodes := base.Episodes(nets)
	if len(episodes) != 1 || episodes[0].Culprit != Internet || episodes[0].Lost != 12 || episodes[0].From != 300_000 || episodes[0].To != 355_000 {
		t.Errorf("%+v", episodes)
	}
}

func TestDNSFailuresAreRareButCount(t *testing.T) {
	nets := series(0, 60, good())
	for i := range nets {
		if i%6 == 0 && i > 10 && i < 40 {
			nets[i].DNS = lost
		}
	}
	if episodes := Baseline(nets).Episodes(nets); len(episodes) != 1 || episodes[0].Culprit != DNS {
		t.Errorf("%+v", episodes)
	}
}

func TestVerdictNeverBlamesWithoutReason(t *testing.T) {
	base := Baseline(series(0, 50, good()))
	fine := base.Now(series(0, 12, good()), Route{Link: record.WiFi})
	if fine.Culprit != Fine || fine.Internet.Time != 120 {
		t.Fatalf("%+v", fine)
	}
	once := series(0, 3, good())
	once[1].DNS = lost
	if state := base.Now(once, Route{Link: record.WiFi}); state.Culprit != Fine {
		t.Errorf("jedna zgubiona odpowiedź to jeszcze nie awaria: %q", state.Culprit)
	}
	if verdict := fine.Verdict(Context{}); verdict.Unknown == "" || slices.ContainsFunc(verdict.Causes, func(cause diagnose.Cause) bool { return cause.Strength == "strong" }) {
		t.Errorf("%+v", verdict)
	}
	if verdict := fine.Verdict(Context{Struggles: true}); !strings.Contains(verdict.Title, "komputer") {
		t.Error(verdict.Title)
	}
	for _, culprit := range []Culprit{Home, Internet, DNS, Unplug, Unclear, Computer} {
		verdict := State{Culprit: culprit}.Verdict(Context{Busy: true, Ports: 80, Hog: "x.exe"})
		if verdict.Title == "" || verdict.Text == "" || len(verdict.Steps) == 0 {
			t.Errorf("%s: %+v", culprit, verdict)
		}
	}
}

func TestTallyCountsPortsOnce(t *testing.T) {
	list := []socket{{1, 50000, false}, {1, 50000, false}, {1, 443, false}, {2, 50001, true}, {0, 50002, false}}
	got := tally(list, 49152, 65535, map[uint32]string{1: "chrome.exe", 2: "gra.exe"})
	if got.Used != 2 || got.Limit != 16384 || got.Programs[0] != (Program{"chrome.exe", 3, 0}) || len(got.Programs) != 3 {
		t.Errorf("%+v", got)
	}
}

func TestOwnConnectionIsCounted(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer listener.Close()
	list, _, _, err := sockets()
	port := uint16(listener.Addr().(*net.TCPAddr).Port)
	if err != nil || !slices.ContainsFunc(list, func(one socket) bool { return one.port == port && !one.udp }) {
		t.Errorf("nie widać portu %d wśród %d połączeń: %v", port, len(list), err)
	}
}

func TestPingThisComputer(t *testing.T) {
	elapsed, err := ping(netip.AddrFrom4([4]byte{127, 0, 0, 1}), time.Second)
	if err != nil || elapsed > time.Second {
		t.Skip("tu nie wolno pingować: ", err)
	}
	t.Log(elapsed)
}

func TestProbeAlwaysAnswers(t *testing.T) {
	result, found := (&Prober{}).Probe(time.Now())
	t.Logf("%+v %+v", result, found)
	if result.Time == 0 {
		t.Error("brak czasu")
	}
	_, _ = Count(nil)
}
