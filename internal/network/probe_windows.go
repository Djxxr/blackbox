package network

import (
	"encoding/binary"
	"net/netip"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/record"
)

var (
	iphlpapi     = syscall.NewLazyDLL("iphlpapi.dll")
	bestRoute    = iphlpapi.NewProc("GetBestRoute")
	createICMP   = iphlpapi.NewProc("IcmpCreateFile")
	closeICMP    = iphlpapi.NewProc("IcmpCloseHandle")
	sendEcho     = iphlpapi.NewProc("IcmpSendEcho")
	getInterface = iphlpapi.NewProc("GetIfEntry2")
)

const (
	typeCable, typeWiFi = 6, 71
	hardwareInterface   = 1
	icmpTimedOut        = 11010
)

// forwardRow to MIB_IPFORWARDROW.
type forwardRow struct {
	destination, mask, policy, next, index, kind, protocol, age, nextAS uint32
	metrics                                                             [5]uint32
}

// interfaceRow to MIB_IF_ROW2.
type interfaceRow struct {
	luid                                     uint64
	index                                    uint32
	guid                                     [16]byte
	alias, description                       [257]uint16
	physicalLength                           uint32
	physical, permanent                      [32]byte
	mtu, kind, tunnel, media, physicalMedium uint32
	access, direction                        uint32
	flags                                    uint8
	operational, admin, connected            uint32
	network                                  [16]byte
	connection                               uint32
	transmitSpeed, receiveSpeed              uint64
	counters                                 [18]uint64
}

func number(address netip.Addr) uintptr {
	bytes := address.As4()
	return uintptr(binary.LittleEndian.Uint32(bytes[:]))
}

func route() Route {
	var row forwardRow
	if code, _, _ := bestRoute.Call(number(outside[0]), 0, uintptr(unsafe.Pointer(&row))); code != 0 {
		return Route{}
	}
	found := Route{Link: record.Tunnel}
	adapter := interfaceRow{index: row.index}
	if code, _, _ := getInterface.Call(uintptr(unsafe.Pointer(&adapter))); code == 0 {
		if adapter.flags&hardwareInterface != 0 {
			switch adapter.kind {
			case typeWiFi:
				found.Link = record.WiFi
			case typeCable:
				found.Link = record.Cable
			}
		}
		if speed := adapter.receiveSpeed / 1_000_000; speed < 1_000_000 { // no data is all ones
			found.Speed = int(speed)
		}
	}
	if row.next != 0 && row.kind == 4 { // 4 is a route through a router, not straight to the network
		var bytes [4]byte
		binary.LittleEndian.PutUint32(bytes[:], row.next)
		found.Router = netip.AddrFrom4(bytes)
	}
	return found
}

// echoReply to ICMP_ECHO_REPLY.
type echoReply struct {
	address, status, roundTrip uint32
	size, reserved             uint16
	data                       uintptr
	options                    [2]uintptr
}

func ping(address netip.Addr, limit time.Duration) (time.Duration, error) {
	if err := sendEcho.Find(); err != nil {
		return 0, errCannot
	}
	handle, _, _ := createICMP.Call()
	if syscall.Handle(handle) == syscall.InvalidHandle {
		return 0, errCannot
	}
	defer closeICMP.Call(handle)
	var payload [8]byte
	var answer struct {
		reply echoReply
		rest  [64]byte
	}
	started := time.Now()
	count, _, err := sendEcho.Call(handle, number(address), uintptr(unsafe.Pointer(&payload)), unsafe.Sizeof(payload), 0,
		uintptr(unsafe.Pointer(&answer)), unsafe.Sizeof(answer), uintptr(limit.Milliseconds()))
	elapsed := time.Since(started)
	if count == 0 {
		return 0, err
	}
	if answer.reply.status != 0 {
		return 0, syscall.Errno(answer.reply.status)
	}
	return elapsed, nil
}
