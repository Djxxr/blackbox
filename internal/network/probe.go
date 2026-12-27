// Package network odpowiada na pytanie „net czy komp?”.
//
// Co kilka sekund pyta osobno router, internet i DNS, więc wiadomo, na którym odcinku coś się psuje.
// Wysyła tylko puste pingi i pytanie o adres example.com. Działa dopiero po włączeniu w oknie.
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

// Dwa niezależne adresy, Cloudflare i Google. Awaria jednego z nich to jeszcze nie awaria internetu.
var outside = []netip.Addr{netip.AddrFrom4([4]byte{1, 1, 1, 1}), netip.AddrFrom4([4]byte{8, 8, 8, 8})}

const (
	patience  = 1500 * time.Millisecond
	dnsEvery  = 30 * time.Second
	dnsLimit  = 3 * time.Second
	dnsName   = "example.com" // nazwa zarezerwowana do takich celów
	lateAfter = time.Second
)

// errCannot znaczy, że system nie pozwala pingować. To co innego niż brak odpowiedzi.
var errCannot = errors.New("the system doesn't allow pinging")

// Route to droga do internetu: czym i przez jaki router.
type Route struct {
	Link   record.Link
	Router netip.Addr // pusty, gdy go nie ma albo nie da się go zapytać
	Speed  int        // Mb/s, zero gdy nie wiadomo
	Signal int        // procent dla Wi-Fi, zero gdy nie wiadomo
}

type Prober struct {
	askedDNS time.Time
}

// Probe pyta wszystkich naraz, więc trwa tyle, co najwolniejsza odpowiedź.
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
				answers[i] = knock(address) // niektóre sieci wycinają pingi, a internet działa
			}
		})
	}
	if started.Sub(p.askedDNS) >= dnsEvery {
		p.askedDNS = started
		ask(func() { result.DNS = askDNS() })
	}
	group.Wait()
	result.Internet = min(answers[0], answers[1])
	// Zamrożony komputer też gubi odpowiedzi, ale to nie wina sieci.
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

// askDNS pyta serwer DNS wprost, z pominięciem pamięci systemu, bo ta odpowiedziałaby nawet bez sieci.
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

// Describe mówi, co widać na tym komputerze bez wysyłania czegokolwiek poza sieć domową.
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
