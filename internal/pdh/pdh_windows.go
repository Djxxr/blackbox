// Package pdh reads the performance counters of Windows, the same ones Task Manager shows.
package pdh

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	library      = syscall.NewLazyDLL("pdh.dll")
	openQuery    = library.NewProc("PdhOpenQueryW")
	closeQuery   = library.NewProc("PdhCloseQuery")
	addCounter   = library.NewProc("PdhAddEnglishCounterW")
	collectQuery = library.NewProc("PdhCollectQueryData")
	formatArray  = library.NewProc("PdhGetFormattedCounterArrayW")
)

const (
	formatDouble = 0x200 | 0x8000
	moreData     = 0x800007d2
	renewEvery   = time.Minute
	settleTime   = 12 * time.Second
)

type Counter struct {
	path           string
	query, counter uintptr
	opened         time.Time
	buffer         []byte
	last           map[string]float64
}

func New(path string) *Counter { return &Counter{path: path} }

func (c *Counter) open() bool {
	if c.query != 0 && time.Since(c.opened) < renewEvery {
		return true
	}
	if time.Since(c.opened) < renewEvery || openQuery.Find() != nil {
		return false
	}
	if c.query != 0 {
		closeQuery.Call(c.query)
	}
	c.query, c.opened = 0, time.Now()
	if code, _, _ := openQuery.Call(0, 0, uintptr(unsafe.Pointer(&c.query))); code != 0 {
		c.query = 0
		return false
	}
	text, _ := syscall.UTF16PtrFromString(c.path)
	if code, _, _ := addCounter.Call(c.query, uintptr(unsafe.Pointer(text)), 0, uintptr(unsafe.Pointer(&c.counter))); code != 0 {
		closeQuery.Call(c.query)
		c.query = 0
		return false
	}
	return true
}

type item struct {
	name   *uint16
	status uint32
	value  float64
}

func (c *Counter) Read() (map[string]float64, bool) {
	if !c.open() {
		return nil, false
	}
	if code, _, _ := collectQuery.Call(c.query); code != 0 {
		return nil, false
	}
	for range 3 {
		size, count := uint32(len(c.buffer)), uint32(0)
		var start unsafe.Pointer
		if size > 0 {
			start = unsafe.Pointer(&c.buffer[0])
		}
		code, _, _ := formatArray.Call(c.counter, formatDouble, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(start))
		if uint32(code) == moreData {
			c.buffer = make([]byte, size+4096)
			continue
		}
		if code != 0 || len(c.buffer) == 0 {
			return c.last, c.last != nil && time.Since(c.opened) < settleTime
		}
		values := make(map[string]float64, count)
		for _, item := range unsafe.Slice((*item)(unsafe.Pointer(&c.buffer[0])), count) {
			if item.name != nil && item.status <= 1 {
				values[wide(item.name)] += item.value
			}
		}
		c.last = values
		return values, true
	}
	return nil, false
}

func wide(text *uint16) string {
	length := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(text), 2*length)) != 0 {
		length++
	}
	return syscall.UTF16ToString(unsafe.Slice(text, length))
}
