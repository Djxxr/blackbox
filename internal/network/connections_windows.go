package network

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

var (
	tcpTable = iphlpapi.NewProc("GetExtendedTcpTable")
	udpTable = iphlpapi.NewProc("GetExtendedUdpTable")
)

const (
	inet4, inet6        = 2, 23
	tcpOwners           = 5 // TCP_TABLE_OWNER_PID_ALL
	udpOwners           = 1 // UDP_TABLE_OWNER_PID
	tableTries          = 5
	firstPort    uint16 = 49152 // the ordinary range of Windows
)

// sockets reads the tables of Windows. The sizes and places of fields come from iprtrmib.h.
func sockets() (list []socket, first, last uint16, err error) {
	for _, table := range []struct {
		call            *syscall.LazyProc
		family, class   uintptr
		size, port, pid int
		udp             bool
	}{
		{tcpTable, inet4, tcpOwners, 24, 8, 20, false},
		{tcpTable, inet6, tcpOwners, 56, 20, 52, false},
		{udpTable, inet4, udpOwners, 12, 4, 8, true},
		{udpTable, inet6, udpOwners, 28, 20, 24, true},
	} {
		data, failure := readTable(table.call, table.family, table.class)
		if failure != nil {
			err = failure
			continue
		}
		if len(data) < 4 {
			continue
		}
		count := int(binary.LittleEndian.Uint32(data))
		for i := range count {
			at := 4 + i*table.size
			if at+table.size > len(data) {
				break
			}
			row := data[at:]
			list = append(list, socket{pid: binary.LittleEndian.Uint32(row[table.pid:]), port: binary.BigEndian.Uint16(row[table.port:]), udp: table.udp})
		}
	}
	if len(list) > 0 {
		err = nil
	}
	return list, firstPort, 65535, err
}

func readTable(call *syscall.LazyProc, family, class uintptr) ([]byte, error) {
	size := uint32(1 << 16)
	for range tableTries { // the table may grow between questions
		data := make([]byte, size)
		code, _, _ := call.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)), 0, family, class, 0)
		switch syscall.Errno(code) {
		case 0:
			return data, nil
		case syscall.ERROR_INSUFFICIENT_BUFFER:
			size += 1 << 14
		default:
			return nil, syscall.Errno(code)
		}
	}
	return nil, syscall.ERROR_INSUFFICIENT_BUFFER
}
