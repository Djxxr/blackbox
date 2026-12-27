package box

import (
	"log"
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/meter"
	"blackbox/internal/network"
	"blackbox/internal/record"
)

const (
	netEvery    = 5 * time.Second
	netEco      = 15 * time.Second
	netDay      = 24 * time.Hour
	netBuckets  = 240
	busyLeast   = 2048 // KB/s, wolniejszy ruch niczego nie zapycha
	mostNetFall = 200
)

// connect pyta router, internet i DNS. Działa tylko po włączeniu w oknie.
func (b *Box) connect(stop <-chan struct{}) {
	prober := network.Prober{}
	due := time.Now()
	failed := ""
	for {
		choices := b.settings.Get()
		every := netEvery
		if choices.Interval > 2 {
			every = netEco
		}
		if choices.Network {
			net, route := prober.Probe(due)
			err := b.samples.AppendNet(net)
			if message := text(err); message != failed {
				failed = message
				log.Printf("Network: %v", err)
			}
			b.mutex.Lock()
			b.nets, b.route = append(network.Recent(b.nets, time.Now()), net), route
			b.mutex.Unlock()
		}
		due = due.Add(every)
		if now := time.Now(); due.Before(now) {
			due = now.Add(every)
		}
		select {
		case <-stop:
			return
		case <-b.netWake:
			due = time.Now()
		case <-time.After(time.Until(due)):
		}
	}
}

// NetPoint to kawałek wykresu. Czasy w dziesiątych milisekundy, a -1 to brak odpowiedzi w całym kawałku.
type NetPoint struct {
	Router   int `json:"router"`
	Internet int `json:"internet"`
	Worst    int `json:"worst"`
	Lost     int `json:"lost"` // procent prób bez odpowiedzi z internetu
}

type Network struct {
	On       bool              `json:"on"`
	State    network.State     `json:"state"`
	Verdict  network.Verdict   `json:"verdict"`
	Base     network.Base      `json:"base"`
	Points   []*NetPoint       `json:"points"` // null tam, gdzie nic nie mierzyło
	Episodes []network.Episode `json:"episodes"`
	Measured int64             `json:"measured"` // ile czasu z tego okresu zmierzono
}

// Network odpowiada, czy zawodzi sieć, czy komputer, i kiedy zawodziła wcześniej.
func (b *Box) Network(from, to int64) (Network, error) {
	now := time.Now()
	result := Network{On: b.settings.Get().Network, Points: make([]*NetPoint, netBuckets)}
	var nets []record.Net
	previous := int64(0)
	if err := b.samples.ReadNet(from, to, func(net record.Net) bool {
		nets = append(nets, net)
		if gap := net.Time - previous; gap < 2*netEco.Milliseconds() {
			result.Measured += gap
		}
		previous = net.Time
		return true
	}); err != nil {
		return result, err
	}
	result.Points = netPoints(nets, from, to)
	result.Base = network.Baseline(nets)
	result.Episodes = result.Base.Episodes(nets)
	busy, own, err := b.traffic(result.Episodes, from, to, now)
	if err != nil {
		return result, err
	}
	b.mutex.Lock()
	recent, route, last := network.Recent(b.nets, now), b.route, b.last
	b.mutex.Unlock()
	result.State = result.Base.Now(recent, route)
	if !result.On {
		return result, nil
	}
	context := network.Context{Busy: busy, Own: own, Struggles: last.CPU >= 950}
	if slowdown, err := b.Slowdown(); err == nil {
		context.Struggles = context.Struggles || slowdown.State == diagnose.Slow
	}
	if connections, err := b.Connections(); err == nil && connections.Limit > 0 {
		context.Ports = connections.Used * 100 / connections.Limit
		if len(connections.Programs) > 0 {
			context.Hog = connections.Programs[0].Name
		}
	}
	result.Verdict = result.State.Verdict(context)
	for i, j := 0, len(result.Episodes)-1; i < j; i, j = i+1, j-1 { // okno pokazuje od najnowszych
		result.Episodes[i], result.Episodes[j] = result.Episodes[j], result.Episodes[i]
	}
	result.Episodes = result.Episodes[:min(len(result.Episodes), mostNetFall)]
	return result, nil
}

// traffic dopisuje do przerw, ile wtedy przesyłał ten komputer, i mówi, czy teraz sam zajmuje łącze.
func (b *Box) traffic(episodes []network.Episode, from, to int64, now time.Time) (busy bool, own int, err error) {
	peak, at := 0, 0
	sums, counts := make([]int, len(episodes)), make([]int, len(episodes))
	recent, recentCount := 0, 0
	err = b.samples.Read(from, to, func(sample record.Sample) bool {
		load := int(sample.NetIn) + int(sample.NetOut)
		peak = max(peak, load)
		for at < len(episodes) && sample.Time > episodes[at].To+netEvery.Milliseconds() {
			at++
		}
		if at < len(episodes) && sample.Time >= episodes[at].From-netEvery.Milliseconds() {
			sums[at] += load
			counts[at]++
		}
		if now.UnixMilli()-sample.Time < lastMinute.Milliseconds() {
			recent += load
			recentCount++
		}
		return true
	})
	full := func(load int) bool { return load >= busyLeast && load*2 >= peak }
	for i := range episodes {
		if counts[i] > 0 {
			episodes[i].Own = sums[i] / counts[i]
			episodes[i].Busy = full(episodes[i].Own)
		}
	}
	if recentCount > 0 {
		own = recent / recentCount
	}
	return full(own), own, err
}

func netPoints(nets []record.Net, from, to int64) []*NetPoint {
	points := make([]*NetPoint, netBuckets)
	type sums struct{ router, routers, internet, internets, asked int }
	totals := make([]sums, netBuckets)
	for _, net := range nets {
		i := min(int((net.Time-from)*netBuckets/max(to-from, 1)), netBuckets-1)
		if points[i] == nil {
			points[i] = &NetPoint{}
		}
		if net.Late {
			continue
		}
		sum := &totals[i]
		if net.Router <= record.Slowest {
			sum.router += int(net.Router)
			sum.routers++
		}
		if net.Internet != record.NotAsked || net.Link == record.NoLink {
			sum.asked++
		}
		if net.Internet <= record.Slowest {
			sum.internet += int(net.Internet)
			sum.internets++
			points[i].Worst = max(points[i].Worst, int(net.Internet))
		}
	}
	for i, point := range points {
		if point == nil {
			continue
		}
		sum := totals[i]
		point.Router, point.Internet = -1, -1
		if sum.routers > 0 {
			point.Router = sum.router / sum.routers
		}
		if sum.internets > 0 {
			point.Internet = sum.internet / sum.internets
		}
		if sum.asked > 0 {
			point.Lost = (sum.asked - sum.internets) * 100 / sum.asked
		}
	}
	return points
}

// Connections liczy połączenia programów w tej chwili.
func (b *Box) Connections() (network.Connections, error) {
	b.mutex.Lock()
	if b.programs == nil {
		b.programs = meter.NewWatch()
	}
	watch := b.programs
	b.mutex.Unlock()
	names, err := watch.Names()
	if err != nil {
		return network.Connections{}, err
	}
	return network.Count(names)
}
