package network

import (
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"blackbox/internal/record"
)

const (
	routeUp      = 1
	routeGateway = 2
)

// route chooses the default route with the lowest cost, just like the kernel.
func route() Route {
	content, _ := os.ReadFile("/proc/net/route")
	found, device, best := Route{}, "", 1<<31
	for line := range strings.Lines(string(content)) {
		fields := strings.Fields(line)
		if len(fields) < 8 || fields[1] != "00000000" || fields[7] != "00000000" {
			continue
		}
		flags, _ := strconv.ParseUint(fields[3], 16, 32)
		metric, _ := strconv.Atoi(fields[6])
		if flags&routeUp == 0 || metric >= best {
			continue
		}
		best, device = metric, fields[0]
		found = Route{Link: record.Tunnel}
		if raw, err := hex.DecodeString(fields[2]); err == nil && len(raw) == 4 && flags&routeGateway != 0 {
			found.Router = netip.AddrFrom4([4]byte{raw[3], raw[2], raw[1], raw[0]})
		}
	}
	if device == "" {
		return found
	}
	system := filepath.Join("/sys/class/net", device)
	if _, err := os.Stat(filepath.Join(system, "device")); err == nil {
		found.Link = record.Cable
	}
	if _, err := os.Stat(filepath.Join(system, "wireless")); err == nil {
		found.Link = record.WiFi
		found.Signal = signal(device)
	}
	if text, err := os.ReadFile(filepath.Join(system, "speed")); err == nil {
		speed, _ := strconv.Atoi(strings.TrimSpace(string(text)))
		found.Speed = max(speed, 0)
	}
	return found
}

func signal(device string) int {
	content, _ := os.ReadFile("/proc/net/wireless")
	for line := range strings.Lines(string(content)) {
		fields := strings.Fields(line)
		if len(fields) > 2 && fields[0] == device+":" {
			quality, _ := strconv.ParseFloat(strings.TrimSuffix(fields[2], "."), 64)
			return min(100, int(quality*100/70)) // the kernel gives quality on a scale up to 70
		}
	}
	return 0
}

// ping uses a socket the kernel allows a standard account to have. It fills in the number and checksum itself.
func ping(address netip.Addr, limit time.Duration) (time.Duration, error) {
	socket, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, syscall.IPPROTO_ICMP)
	if err != nil {
		return 0, errCannot
	}
	defer syscall.Close(socket)
	wait := syscall.NsecToTimeval(limit.Nanoseconds())
	if err := syscall.SetsockoptTimeval(socket, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &wait); err != nil {
		return 0, err
	}
	packet := make([]byte, 16)
	packet[0] = 8 // echo request
	binary.BigEndian.PutUint16(packet[6:], 1)
	started := time.Now()
	if err := syscall.Sendto(socket, packet, 0, &syscall.SockaddrInet4{Addr: address.As4()}); err != nil {
		return 0, err
	}
	answer := make([]byte, 64)
	for {
		size, _, err := syscall.Recvfrom(socket, answer, 0)
		switch {
		case err == syscall.EINTR && time.Since(started) < limit:
			continue
		case err != nil:
			return 0, err
		case size > 0 && answer[0] == 0: // echo reply
			return time.Since(started), nil
		case time.Since(started) > limit:
			return 0, syscall.ETIMEDOUT
		}
	}
}
