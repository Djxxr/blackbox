package network

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/record"
)

// Culprit to odcinek, na którym coś się zepsuło.
type Culprit string

const (
	Fine     Culprit = ""
	Home     Culprit = "home"     // między komputerem a routerem
	Internet Culprit = "internet" // za routerem
	DNS      Culprit = "dns"
	Unplug   Culprit = "link"     // komputer w ogóle nie jest połączony
	Unclear  Culprit = "unclear"  // router nie odpowiada na pingi, więc nie da się rozdzielić
	Computer Culprit = "computer" // pomiar spóźnił się przez sam komputer
)

// Base to zwykłe czasy z tego łącza. Bez nich nie wiadomo, co jest dla niego wolne.
type Base struct {
	Router   int  `json:"router"` // dziesiąte milisekundy, zero gdy nieznane
	Internet int  `json:"internet"`
	Talks    bool `json:"talks"` // czy router w ogóle odpowiada na pingi
}

const (
	slowRouter   = 300 // 30 ms
	slowInternet = 800 // 80 ms
	slowDNS      = 10_000
	talksShare   = 10 // procent odpowiedzi, od którego milczenie routera coś znaczy

	joinGap    = 30_000 // milisekundy
	joinDNS    = 95_000
	leastBad   = 3
	recentSpan = 60_000
	leastNow   = 2 // jedna zgubiona odpowiedź jeszcze nic nie znaczy
)

func Baseline(nets []record.Net) Base {
	var router, internet []int
	asked := 0
	for _, net := range nets {
		if net.Router != record.NotAsked {
			asked++
		}
		if net.Router <= record.Slowest {
			router = append(router, int(net.Router))
		}
		if net.Internet <= record.Slowest {
			internet = append(internet, int(net.Internet))
		}
	}
	return Base{Router: median(router), Internet: median(internet), Talks: asked > 0 && len(router)*100 >= asked*talksShare}
}

func median(values []int) int {
	if len(values) == 0 {
		return 0
	}
	slices.Sort(values)
	return values[len(values)/2]
}

// Judge ocenia jedną próbę.
func (b Base) Judge(net record.Net) Culprit {
	late := func(value uint16, usual, least int) bool {
		return value <= record.Slowest && int(value) > max(3*usual, usual+least/2, least)
	}
	switch {
	case net.Late:
		return Computer
	case net.Link == record.NoLink:
		return Unplug
	case net.Internet == record.NoAnswer && !b.Talks:
		return Unclear
	case net.Internet == record.NoAnswer && net.Router == record.NoAnswer:
		return Home
	case net.Internet == record.NoAnswer:
		return Internet
	case late(net.Internet, b.Internet, slowInternet):
		if !b.Talks {
			return Unclear
		}
		if late(net.Router, b.Router, slowRouter) || net.Router == record.NoAnswer {
			return Home
		}
		return Internet
	case net.DNS == record.NoAnswer || net.DNS <= record.Slowest && net.DNS > slowDNS:
		return DNS
	}
	return Fine
}

// Episode to okres, w którym połączenie było złe.
type Episode struct {
	From    int64   `json:"from"`
	To      int64   `json:"to"`
	Culprit Culprit `json:"culprit"`
	WiFi    bool    `json:"wifi"`
	Lost    int     `json:"lost"`  // prób bez odpowiedzi z internetu
	Tried   int     `json:"tried"` // wszystkich złych prób
	Worst   int     `json:"worst"` // najwolniejsza odpowiedź, dziesiąte milisekundy
	Own     int     `json:"own"`   // średni ruch tego komputera w KB/s
	Busy    bool    `json:"busy"`  // ten ruch był blisko największego, jaki tu widziano

	votes map[Culprit]int
}

// Episodes łączy złe próby w okresy. Pojedyncza zgubiona odpowiedź to normalna rzecz i nic nie znaczy.
func (b Base) Episodes(nets []record.Net) []Episode {
	found := []Episode{}
	var current *Episode
	finish := func() {
		if current != nil {
			for culprit, count := range current.votes {
				if best := current.votes[current.Culprit]; count > best || count == best && culprit > current.Culprit {
					current.Culprit = culprit
				}
			}
			if current.Tried >= leastBad || current.Culprit == DNS && current.Tried >= leastBad-1 {
				found = append(found, *current)
			}
		}
		current = nil
	}
	for _, net := range nets {
		culprit := b.Judge(net)
		if culprit == Fine || culprit == Computer {
			continue
		}
		gap := int64(joinGap)
		if culprit == DNS {
			gap = joinDNS
		}
		if current != nil && net.Time-current.To > gap {
			finish()
		}
		if current == nil {
			current = &Episode{From: net.Time, votes: map[Culprit]int{}}
		}
		current.To = net.Time
		current.Tried++
		current.votes[culprit]++
		current.WiFi = net.Link == record.WiFi
		if net.Internet == record.NoAnswer {
			current.Lost++
		} else if net.Internet <= record.Slowest {
			current.Worst = max(current.Worst, int(net.Internet))
		}
	}
	finish()
	return found
}

// State to połączenie z ostatniej minuty.
type State struct {
	Known    bool    `json:"known"`
	Culprit  Culprit `json:"culprit"`
	Link     string  `json:"link"`
	Speed    int     `json:"speed"`
	Signal   int     `json:"signal"`
	Router   Answer  `json:"router"`
	Internet Answer  `json:"internet"`
	DNS      Answer  `json:"dns"`
}

// Answer streszcza odpowiedzi jednego rozmówcy.
type Answer struct {
	Asked int `json:"asked"`
	Lost  int `json:"lost"`
	Time  int `json:"time"` // mediana, dziesiąte milisekundy
}

var links = map[record.Link]string{record.NoLink: "none", record.Cable: "cable", record.WiFi: "wifi", record.Tunnel: "tunnel"}

// Now streszcza ostatnie próby. Winny jest dopiero wtedy, gdy zła była co najmniej co czwarta.
func (b Base) Now(recent []record.Net, route Route) State {
	state := State{Known: len(recent) > 0, Link: links[route.Link], Speed: route.Speed, Signal: route.Signal}
	votes := map[Culprit]int{}
	bad := 0
	for _, net := range recent {
		if culprit := b.Judge(net); culprit != Fine {
			votes[culprit]++
			bad++
		}
	}
	answer := func(pick func(record.Net) uint16) Answer {
		var result Answer
		var times []int
		for _, net := range recent {
			switch value := pick(net); {
			case value == record.NotAsked:
			case value == record.NoAnswer:
				result.Asked++
				result.Lost++
			default:
				result.Asked++
				times = append(times, int(value))
			}
		}
		result.Time = median(times)
		return result
	}
	state.Router = answer(func(net record.Net) uint16 { return net.Router })
	state.Internet = answer(func(net record.Net) uint16 { return net.Internet })
	state.DNS = answer(func(net record.Net) uint16 { return net.DNS })
	if bad >= leastNow && bad*4 >= len(recent) || votes[DNS] >= leastNow {
		for culprit, count := range votes {
			if best := votes[state.Culprit]; count > best || count == best && culprit > state.Culprit {
				state.Culprit = culprit
			}
		}
	}
	return state
}

// Verdict to odpowiedź zwykłym językiem: fakty osobno, przyczyny osobno.
type Verdict struct {
	Title   string           `json:"title"`
	Text    string           `json:"text"`
	Causes  []diagnose.Cause `json:"causes"`
	Steps   []string         `json:"steps"`
	Unknown string           `json:"unknown"`
}

// Context to to, co o tej samej chwili wiadomo z reszty Blackboxa.
type Context struct {
	Struggles bool // komputer sam nie nadąża
	Busy      bool // ten komputer zajmuje łącze
	Own       int  // KB/s
	Ports     int  // procent zajętych portów wychodzących
	Hog       string
}

func (s State) Verdict(context Context) Verdict {
	verdict := Verdict{Causes: []diagnose.Cause{}, Steps: []string{}}
	cause := func(strength diagnose.Strength, text, why string) {
		verdict.Causes = append(verdict.Causes, diagnose.Cause{Text: text, Strength: strength, Why: why})
	}
	step := func(steps ...string) { verdict.Steps = append(verdict.Steps, steps...) }
	wifi := s.Link == "wifi"
	switch s.Culprit {
	case Fine:
		verdict.Title, verdict.Text = "Internet działa dobrze", "Router, internet i DNS odpowiadają normalnie. Jeśli coś teraz laguje, to raczej nie przez łącze."
		if s.Router.Asked == s.Router.Lost { // milczący router nie może „odpowiadać normalnie”
			verdict.Text = "Internet i DNS odpowiadają normalnie. Jeśli coś teraz laguje, to raczej nie przez łącze."
		}
		if context.Struggles {
			verdict.Title = "Net jest dobry, za to komputer nie nadąża"
			cause(diagnose.Strong, "Zajęty komputer", "W ostatnich 2 minutach nie nadążał z pracą, a połączenie było w porządku.")
			step("Zobacz w Optimize, Slowdown, co go zajmuje.")
		} else {
			cause(diagnose.Possible, "Serwer gry albo strony", "Stąd nie widać, co dzieje się po drugiej stronie. Sprawdź, czy inne gry i strony działają.")
		}
		verdict.Unknown = "Blackbox sprawdza drogę do dwóch dużych sieci. Droga do konkretnego serwera gry może być gorsza."
	case Computer:
		verdict.Title, verdict.Text = "To raczej komputer", "Pomiary sieci spóźniały się, zanim w ogóle wyszły z komputera, więc o łączu nic teraz nie mówią."
		cause(diagnose.Strong, "Zajęty komputer", "Nie zdążył na czas uruchomić samego pomiaru.")
		step("Zobacz w Optimize, Slowdown, co go zajmuje.")
	case Unplug:
		verdict.Title, verdict.Text = "Komputer nie jest połączony z siecią", "System nie ma żadnej drogi do internetu."
		step("Sprawdź kabel albo Wi-Fi i to, czy nie jest włączony tryb samolotowy.", "Zrestartuj router, jeśli inne urządzenia też nie mają sieci.")
	case Home:
		verdict.Title, verdict.Text = "Problem jest w domu, a nie u operatora", "Psuje się już odcinek między komputerem a routerem."
		if wifi {
			cause(diagnose.Strong, "Słabe albo zakłócone Wi-Fi", "Komputer łączy się przez Wi-Fi i nie dostaje na czas odpowiedzi od routera.")
			step("Podłącz się na chwilę kablem. Jeśli pomoże, winne jest Wi-Fi.", "Podejdź bliżej routera albo przełącz się na sieć 5 GHz.")
		} else {
			cause(diagnose.Possible, "Kabel albo port", "Komputer jest połączony kablem, a router odpowiada z opóźnieniem albo wcale.")
			step("Wymień kabel i spróbuj innego portu w routerze.")
		}
		cause(diagnose.Possible, "Przeciążony router", "Router odpowiada wolno także wtedy, gdy ktoś inny w domu mocno używa sieci.")
		step("Zrestartuj router.")
		verdict.Unknown = "Bez sprawdzenia na drugim urządzeniu nie wiadomo, czy winny jest router, czy karta sieciowa tego komputera."
	case Internet:
		verdict.Title, verdict.Text = "Problem jest za routerem", "Router odpowiada normalnie, a internet za nim nie."
		cause(diagnose.Strong, "Operator albo jego łącze", "Sieć domowa działa, a dwa niezależne adresy w internecie odpowiadają wolno albo wcale.")
		step("Sprawdź internet na telefonie w tej samej sieci.", "Zrestartuj modem albo router. Jeśli wraca, wyślij operatorowi listę przerw z tej strony.")
		verdict.Unknown = "Modem i router w jednym pudełku potrafią odpowiadać dobrze, nawet gdy zepsuła się ich część od strony operatora."
	case DNS:
		verdict.Title, verdict.Text = "Internet działa, ale DNS nie", "Połączenie jest dobre, za to zamiana nazw stron na adresy trwa za długo albo zawodzi. Strony wtedy się nie otwierają, a trwające gry i rozmowy działają."
		cause(diagnose.Strong, "Serwer DNS operatora albo router", "Pytania o adres nie dostają odpowiedzi, choć pingi przechodzą.")
		step("Ustaw w routerze albo w systemie inny DNS, np. 1.1.1.1 albo 9.9.9.9.", "Wyczyść pamięć DNS w Optimize, Maintenance.")
	case Unclear:
		verdict.Title, verdict.Text = "Internet nie odpowiada", "Ten router nie odpowiada na pingi, więc nie da się powiedzieć, czy problem jest w domu, czy za nim."
		if s.Link == "tunnel" {
			verdict.Text = "Ruch idzie przez VPN albo wirtualną kartę, więc router domowy jest stąd niewidoczny."
			cause(diagnose.Possible, "VPN", "Cały ruch przechodzi przez niego.")
			step("Wyłącz na chwilę VPN i zobacz, czy coś się zmieni.")
		}
		step("Sprawdź internet na telefonie w tej samej sieci Wi-Fi.")
	}
	if context.Busy && s.Culprit != Fine && s.Culprit != Unplug {
		cause(diagnose.Strong, "Ten komputer zajmuje całe łącze", fmt.Sprintf("Przesyła teraz około %d MB/s, prawie tyle, co najwięcej w ostatniej dobie. Pełne łącze podnosi ping.", max(1, context.Own/1024)))
		step("Wstrzymaj pobieranie, np. w Steamie albo Windows Update.")
	}
	if context.Ports >= 50 {
		cause(diagnose.Strong, "Program otwiera za dużo połączeń", fmt.Sprintf("Zajęte jest %d%% portów wychodzących, najwięcej przez %s. Gdy się skończą, nowe połączenia nie działają.", context.Ports, context.Hog))
		step("Zamknij ten program albo go zaktualizuj.")
	}
	rank := []diagnose.Strength{diagnose.Strong, diagnose.Possible, diagnose.Weak}
	slices.SortStableFunc(verdict.Causes, func(a, b diagnose.Cause) int {
		return cmp.Compare(slices.Index(rank, a.Strength), slices.Index(rank, b.Strength))
	})
	return verdict
}

// Recent zostawia próby z ostatniej minuty.
func Recent(nets []record.Net, now time.Time) []record.Net {
	return slices.DeleteFunc(slices.Clone(nets), func(net record.Net) bool { return now.UnixMilli()-net.Time > recentSpan })
}
