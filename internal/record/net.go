package record

import "encoding/binary"

// Net is one attempt to connect. Times are in tenths of a millisecond.
type Net struct {
	Time     int64
	Link     Link
	Router   uint16
	Internet uint16 // the faster answer of two independent addresses
	DNS      uint16
	Late     bool // the measurement itself was late, so it tells about the computer, not the network
}

const (
	NoAnswer = 0xffff
	NotAsked = 0xfffe
	Slowest  = 0xfffd
)

// Link says what the computer is connected with.
type Link uint8

const (
	NoLink Link = iota
	Cable
	WiFi
	Tunnel // VPN: the home router is behind it, so it can't be asked separately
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
