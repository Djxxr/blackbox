// Package network answers the question "network or computer?".
//
// Every few seconds it asks the router, the internet and DNS separately, so it is known in which section something breaks.
// It sends only empty pings and a question for the address of example.com. It works only after being turned on in the window.
package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"blackbox/internal/record"
)

// Two independent addresses, Cloudflare and Google. When one of them fails, the internet hasn't failed yet.
var outside = []netip.Addr{netip.AddrFrom4([4]byte{1, 1, 1, 1}), netip.AddrFrom4([4]byte{8, 8, 8, 8})}

const (
	patience  = 1500 * time.Millisecond
	dnsEvery  = 30 * time.Second
	dnsLimit  = 3 * time.Second
	dnsName   = "example.com" // a name reserved for such purposes
	lateAfter = time.Second
)

// errCannot means that the system doesn't allow pinging. That is something else than no answer.
var errCannot = errors.New("the system doesn't allow pinging")

// Route is the way to the internet: by what and through which router.
type Route struct {
	Link   record.Link
	Router netip.Addr // empty when there isn't one or it can't be asked
	Speed  int        // Mb/s, zero when not known
	Signal int        // percent for Wi-Fi, zero when not known
}

type Prober struct {
	askedDNS time.Time
}

// Probe asks everyone at once, so it takes as long as the slowest answer.
func (p *Prober) Probe(due time.Time) (record.Net, Route) {
	started := time.Now()
	route := route()
	result := record.Net{Time: started.UnixMilli(), Link: route.Link, Router: record.NotAsked, Internet: record.NotAsked, DNS: record.NotAsked}
	result.Late = started.Sub(due) > lateAfter
	if route.Link == record.NoLink {
		return result, route
	}
	var group sync.WaitGroup
	ask := func(question func()) {
		group.Add(1)
		go func() { defer group.Done(); question() }()
	}
	if route.Router.IsValid() {
		ask(func() { result.Router = measure(route.Router) })
	}
	answers := make([]uint16, len(outside))
	for i, address := range outside {
		ask(func() {
			if answers[i] = measure(address); answers[i] >= record.NotAsked {
				answers[i] = knock(address) // some networks cut out pings while the internet works
			}
		})
	}
	if started.Sub(p.askedDNS) >= dnsEvery {
		p.askedDNS = started
		ask(func() { result.DNS = askDNS() })
	}
	group.Wait()
	result.Internet = min(answers[0], answers[1])
	// A frozen computer loses answers too, but that isn't the network's fault.
	if time.Since(started) > 2*patience+dnsLimit+lateAfter {
		result.Late = true
	}
	return result, route
}

func tenths(elapsed time.Duration) uint16 {
	return uint16(min(elapsed/(100*time.Microsecond), record.Slowest))
}

func measure(address netip.Addr) uint16 {
	elapsed, err := ping(address, patience)
	switch {
	case err == nil:
		return tenths(elapsed)
	case errors.Is(err, errCannot):
		return record.NotAsked
	}
	return record.NoAnswer
}

func knock(address netip.Addr) uint16 {
	started := time.Now()
	connection, err := net.DialTimeout("tcp4", netip.AddrPortFrom(address, 443).String(), patience)
	if err != nil {
		return record.NoAnswer
	}
	connection.Close()
	return tenths(time.Since(started))
}

// askDNS asks the DNS server directly, bypassing the system's cache, because that would answer even without a network.
func askDNS() uint16 {
	ctx, cancel := context.WithTimeout(context.Background(), dnsLimit)
	defer cancel()
	started := time.Now()
	_, err := (&net.Resolver{PreferGo: true}).LookupNetIP(ctx, "ip4", dnsName)
	var failure *net.DNSError
	if err != nil && !(errors.As(err, &failure) && failure.IsNotFound) {
		return record.NoAnswer
	}
	return tenths(time.Since(started))
}

// Describe says what can be seen on this computer without sending anything beyond the home network.
func Describe() string {
	found := route()
	text := fmt.Sprintf("connection %s, %d Mb/s, signal %d%%", links[found.Link], found.Speed, found.Signal)
	if found.Router.IsValid() {
		if answer := measure(found.Router); answer <= record.Slowest {
			text += fmt.Sprintf(", the router responds in %.1f ms", float64(answer)/10)
		} else {
			text += ", the router doesn't answer pings"
		}
	}
	return text
}
