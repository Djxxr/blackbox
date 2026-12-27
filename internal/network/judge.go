package network

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/record"
)

// Culprit is the section where something broke.
type Culprit string

const (
	Fine     Culprit = ""
	Home     Culprit = "home"     // between the computer and the router
	Internet Culprit = "internet" // beyond the router
	DNS      Culprit = "dns"
	Unplug   Culprit = "link"     // the computer isn't connected at all
	Unclear  Culprit = "unclear"  // the router doesn't answer pings, so the two can't be told apart
	Computer Culprit = "computer" // the measurement was late because of the computer itself
)

// Base is the ordinary times of this link. Without them we don't know what is slow for it.
type Base struct {
	Router   int  `json:"router"` // tenths of a millisecond, zero when not known
	Internet int  `json:"internet"`
	Talks    bool `json:"talks"` // whether the router answers pings at all
}

const (
	slowRouter   = 300 // 30 ms
	slowInternet = 800 // 80 ms
	slowDNS      = 10_000
	talksShare   = 10 // the percentage of answers from which the router's silence means something

	joinGap    = 30_000 // milisekundy
	joinDNS    = 95_000
	leastBad   = 3
	recentSpan = 60_000
	leastNow   = 2 // one lost answer means nothing yet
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

// Judge assesses one attempt.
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

// Episode is a period in which the connection was bad.
type Episode struct {
	From    int64   `json:"from"`
	To      int64   `json:"to"`
	Culprit Culprit `json:"culprit"`
	WiFi    bool    `json:"wifi"`
	Lost    int     `json:"lost"`  // attempts without an answer from the internet
	Tried   int     `json:"tried"` // all bad attempts
	Worst   int     `json:"worst"` // the slowest answer, tenths of a millisecond
	Own     int     `json:"own"`   // average traffic of this computer in KB/s
	Busy    bool    `json:"busy"`  // this traffic was close to the highest ever seen here

	votes map[Culprit]int
}

// Episodes joins bad attempts into periods. A single lost answer is a normal thing and means nothing.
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

// State is the connection in the last minute.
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

// Answer sums up the answers of one party.
type Answer struct {
	Asked int `json:"asked"`
	Lost  int `json:"lost"`
	Time  int `json:"time"` // median, tenths of a millisecond
}

var links = map[record.Link]string{record.NoLink: "none", record.Cable: "cable", record.WiFi: "wifi", record.Tunnel: "tunnel"}

// Now sums up the last attempts. There is a culprit only when at least one in four was bad.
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

// Verdict is an answer in plain language: facts separately, causes separately.
type Verdict struct {
	Title   string           `json:"title"`
	Text    string           `json:"text"`
	Causes  []diagnose.Cause `json:"causes"`
	Steps   []string         `json:"steps"`
	Unknown string           `json:"unknown"`
}

// Context is what the rest of Blackbox knows about the same moment.
type Context struct {
	Struggles bool // the computer itself can't keep up
	Busy      bool // this computer fills the link
	Own       int  // KB/s
	Ports     int  // percent of outgoing ports in use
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
		verdict.Title, verdict.Text = "The internet works well", "The router, the internet and DNS respond normally. If something is lagging now, it's probably not the connection."
		if s.Router.Asked == s.Router.Lost { // a silent router can't "answer normally"
			verdict.Text = "The internet and DNS respond normally. If something is lagging now, it's probably not the connection."
		}
		if context.Struggles {
			verdict.Title = "The network is fine, but the computer can't keep up"
			cause(diagnose.Strong, "A busy computer", "It couldn't keep up with its work in the last 2 minutes, and the connection was fine.")
			step("See in Optimize, Slowdown what is keeping it busy.")
		} else {
			cause(diagnose.Possible, "The game or website server", "What happens on the other side can't be seen from here. Check whether other games and websites work.")
		}
		verdict.Unknown = "Blackbox checks the route to two large networks. The route to a particular game server may be worse."
	case Computer:
		verdict.Title, verdict.Text = "It's probably the computer", "The network measurements were late before they even left the computer, so they say nothing about the connection right now."
		cause(diagnose.Strong, "A busy computer", "It didn't manage to start the measurement itself on time.")
		step("See in Optimize, Slowdown what is keeping it busy.")
	case Unplug:
		verdict.Title, verdict.Text = "The computer isn't connected to a network", "The system has no route to the internet."
		step("Check the cable or Wi-Fi, and whether airplane mode is on.", "Restart the router if other devices have no network either.")
	case Home:
		verdict.Title, verdict.Text = "The problem is at home, not at the provider", "Already the stretch between the computer and the router is failing."
		if wifi {
			cause(diagnose.Strong, "Weak or disturbed Wi-Fi", "The computer connects over Wi-Fi and doesn't get replies from the router in time.")
			step("Connect with a cable for a moment. If that helps, Wi-Fi is to blame.", "Move closer to the router or switch to a 5 GHz network.")
		} else {
			cause(diagnose.Possible, "Cable or port", "The computer is connected with a cable, and the router responds late or not at all.")
			step("Replace the cable and try another port on the router.")
		}
		cause(diagnose.Possible, "An overloaded router", "The router also responds slowly when someone else at home uses the network heavily.")
		step("Restart the router.")
		verdict.Unknown = "Without checking a second device it isn't known whether the router or this computer's network adapter is to blame."
	case Internet:
		verdict.Title, verdict.Text = "The problem is beyond the router", "The router responds normally, but the internet behind it doesn't."
		cause(diagnose.Strong, "The provider or its line", "The home network works, while two independent internet addresses respond slowly or not at all.")
		step("Check the internet on a phone on the same network.", "Restart the modem or router. If it comes back, send the provider the list of outages from this page.")
		verdict.Unknown = "A combined modem and router can respond well even when its provider side has failed."
	case DNS:
		verdict.Title, verdict.Text = "The internet works, but DNS doesn't", "The connection is good, but turning website names into addresses takes too long or fails. Websites don't open then, while ongoing games and calls work."
		cause(diagnose.Strong, "The provider's DNS server or the router", "Address requests get no answer although pings go through.")
		step("Set another DNS in the router or the system, e.g. 1.1.1.1 or 9.9.9.9.", "Clear the DNS cache in Optimize, Maintenance.")
	case Unclear:
		verdict.Title, verdict.Text = "The internet isn't responding", "This router doesn't answer pings, so it can't be said whether the problem is at home or beyond it."
		if s.Link == "tunnel" {
			verdict.Text = "Traffic goes through a VPN or a virtual adapter, so the home router can't be seen from here."
			cause(diagnose.Possible, "VPN", "All traffic goes through it.")
			step("Turn off the VPN for a moment and see whether anything changes.")
		}
		step("Check the internet on a phone on the same Wi-Fi network.")
	}
	if context.Busy && s.Culprit != Fine && s.Culprit != Unplug {
		cause(diagnose.Strong, "This computer is using up the whole connection", fmt.Sprintf("It's transferring about %d MB/s now, close to the most in the last day. A full connection raises the ping.", max(1, context.Own/1024)))
		step("Pause downloads, e.g. in Steam or Windows Update.")
	}
	if context.Ports >= 50 {
		cause(diagnose.Strong, "A program opens too many connections", fmt.Sprintf("%d%% of outgoing ports are in use, most of them by %s. When they run out, new connections don't work.", context.Ports, context.Hog))
		step("Close that program or update it.")
	}
	rank := []diagnose.Strength{diagnose.Strong, diagnose.Possible, diagnose.Weak}
	slices.SortStableFunc(verdict.Causes, func(a, b diagnose.Cause) int {
		return cmp.Compare(slices.Index(rank, a.Strength), slices.Index(rank, b.Strength))
	})
	return verdict
}

// Recent keeps the attempts from the last minute.
func Recent(nets []record.Net, now time.Time) []record.Net {
	return slices.DeleteFunc(slices.Clone(nets), func(net record.Net) bool { return now.UnixMilli()-net.Time > recentSpan })
}
