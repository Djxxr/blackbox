package network

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// sockets reads the kernel's tables and looks for owners by open files. Without an administrator only your own programs are visible.
func sockets() (list []socket, first, last uint16, err error) {
	first, last = 32768, 60999
	if text, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range"); err == nil {
		fmt.Sscan(string(text), &first, &last)
	}
	owners := map[string]uint32{}
	links, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	for _, link := range links {
		target, err := os.Readlink(link)
		if inode, found := strings.CutPrefix(target, "socket:["); err == nil && found {
			pid, _ := strconv.ParseUint(strings.Split(link, "/")[2], 10, 32)
			owners[strings.TrimSuffix(inode, "]")] = uint32(pid)
		}
	}
	for _, table := range []string{"tcp", "tcp6", "udp", "udp6"} {
		content, failure := os.ReadFile("/proc/net/" + table)
		if failure != nil {
			continue
		}
		for i, line := range strings.Split(string(content), "\n") {
			fields := strings.Fields(line)
			if i == 0 || len(fields) < 10 {
				continue
			}
			_, port, _ := strings.Cut(fields[1], ":")
			number, _ := strconv.ParseUint(port, 16, 16)
			list = append(list, socket{pid: owners[fields[9]], port: uint16(number), udp: strings.HasPrefix(table, "udp")})
		}
	}
	return list, first, last, nil
}
