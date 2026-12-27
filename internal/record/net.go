package record

import "encoding/binary"

// Net to jedna próba połączenia. Czasy są w dziesiątych milisekundy.
type Net struct {
	Time     int64
	Link     Link
	Router   uint16
	Internet uint16 // szybsza odpowiedź z dwóch niezależnych adresów
	DNS      uint16
	Late     bool // sam pomiar się spóźnił, więc mówi o komputerze, a nie o sieci
}

const (
	NoAnswer = 0xffff
	NotAsked = 0xfffe
	Slowest  = 0xfffd
)

// Link mówi, czym komputer jest połączony.
type Link uint8

const (
	NoLink Link = iota
	Cable
	WiFi
	Tunnel // VPN: router domowy jest za nim, więc nie da się go zapytać osobno
)

const netSize = 8 + 1 + 3*2 + 1

func (l *Log) AppendNet(net Net) error {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if err := l.ready(net.Time); err != nil {
		return err
	}
	order := binary.LittleEndian
	payload := order.AppendUint64([]byte{frameNet}, uint64(net.Time))
	payload = append(payload, byte(net.Link))
	for _, value := range []uint16{net.Router, net.Internet, net.DNS} {
		payload = order.AppendUint16(payload, value)
	}
	late := byte(0)
	if net.Late {
		late = 1
	}
	return l.write(frame(nil, append(payload, late)))
}

func decodeNet(data []byte) (Net, bool) {
	if len(data) < netSize {
		return Net{}, false
	}
	order := binary.LittleEndian
	return Net{
		Time: int64(order.Uint64(data)), Link: Link(data[8]),
		Router: order.Uint16(data[9:]), Internet: order.Uint16(data[11:]), DNS: order.Uint16(data[13:]), Late: data[15] != 0,
	}, true
}
