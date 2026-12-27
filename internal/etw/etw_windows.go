// Package etw słucha na żywo zdarzeń Windowsa. Zna tylko tyle, ile potrzeba do złapania freeze'a i policzenia klatek.
package etw

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	realTime     = 0x100
	systemLogger = 0x02000000 // własna sesja obok „NT Kernel Logger”, więc nie przeszkadza innym programom
	tracedGUID   = 0x20000
	recordMode   = 0x10000000
	rawTime      = 0x1000
	controlStop  = 1
	enable       = 1
	alreadyThere = 183
	denied       = 5
	information  = 4
	filterByID   = 0x80000200

	propertiesSize = 120
	nameRoom       = 256
)

var (
	advapi32     = syscall.NewLazyDLL("advapi32.dll")
	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	startTrace   = advapi32.NewProc("StartTraceW")
	controlTrace = advapi32.NewProc("ControlTraceW")
	openTrace    = advapi32.NewProc("OpenTraceW")
	processTrace = advapi32.NewProc("ProcessTrace")
	closeTrace   = advapi32.NewProc("CloseTrace")
	enableTrace  = advapi32.NewProc("EnableTraceEx2")
	counterNow   = kernel32.NewProc("QueryPerformanceCounter")
	counterRate  = kernel32.NewProc("QueryPerformanceFrequency")
)

// ErrDenied znaczy, że zwykłe konto nie może słuchać tych zdarzeń.
var ErrDenied = errors.New("Windows requires an administrator for this")

// Event to jedno zdarzenie. Data jest ważna tylko w trakcie wywołania.
type Event struct {
	Provider syscall.GUID
	ID       uint16
	Op       uint8
	Process  uint32
	Ticks    int64
	Data     []byte
}

// Source to dostawca i te jego zdarzenia, które są potrzebne. Reszty Windows nawet nie przekaże.
type Source struct {
	Provider syscall.GUID
	Keywords uint64
	Events   []uint16
}

// Clock zamienia tyknięcia zdarzeń na czas.
type Clock struct {
	Rate  float64 // na sekundę
	Zero  int64
	Start time.Time
}

func NewClock() Clock {
	var zero, rate int64
	counterRate.Call(uintptr(unsafe.Pointer(&rate)))
	counterNow.Call(uintptr(unsafe.Pointer(&zero)))
	return Clock{float64(max(1, rate)), zero, time.Now()}
}

func (c Clock) Length(ticks int64) time.Duration {
	return time.Duration(float64(ticks) / c.Rate * float64(time.Second))
}
func (c Clock) Moment(ticks int64) time.Time { return c.Start.Add(c.Length(ticks - c.Zero)) }

// properties to EVENT_TRACE_PROPERTIES.
type properties struct {
	size, provider                                                       uint32
	history                                                              uint64
	stamp                                                                int64
	guid                                                                 syscall.GUID
	clock, flags                                                         uint32
	bufferSize, leastBuffers, mostBuffers, mostFile, mode, flush, enable uint32
	age                                                                  int32
	buffers, free, lost, written, logLost, realLost                      uint32
	thread                                                               uintptr
	fileName, loggerName                                                 uint32
}

// logfile to EVENT_TRACE_LOGFILEW. Środek opisuje tylko nagrania z plików.
type logfile struct {
	file, logger *uint16
	now          int64
	read, mode   uint32
	_            [368]byte
	buffered     uintptr
	_            [16]byte
	record       uintptr
	kernel       uint32
	context      uintptr
}

// record to EVENT_RECORD.
type record struct {
	size, kind, flags, property uint16
	thread, process             uint32
	stamp                       int64
	provider                    syscall.GUID
	id                          uint16
	version, channel, level, op uint8
	task                        uint16
	keyword                     uint64
	spent                       uint64
	activity                    syscall.GUID
	context                     uint32
	extended, length            uint16
	extra, data, user           unsafe.Pointer
}

// parameters to ENABLE_TRACE_PARAMETERS razem z opisem filtra.
type parameters struct {
	version, property, control uint32
	source                     syscall.GUID
	filters                    unsafe.Pointer
	count                      uint32
}

type descriptor struct {
	place      unsafe.Pointer
	size, kind uint32
}

// Session to działające nasłuchiwanie.
type Session struct {
	name     *uint16
	handle   uint64
	consumer uintptr
	finished chan struct{}
	system   uint32
	guid     syscall.GUID
}

func (s *Session) properties() []byte {
	memory := make([]byte, propertiesSize+2*nameRoom)
	own := (*properties)(unsafe.Pointer(&memory[0]))
	own.size, own.guid, own.clock, own.flags = uint32(len(memory)), s.guid, 1, tracedGUID
	own.bufferSize, own.leastBuffers, own.mostBuffers, own.flush = 256, 16, 64, 1
	own.mode, own.enable = realTime, s.system
	if s.system != 0 {
		own.mode |= systemLogger
	}
	own.loggerName = propertiesSize
	return memory
}

func (s *Session) end() int64 {
	memory := s.properties()
	controlTrace.Call(0, uintptr(unsafe.Pointer(s.name)), uintptr(unsafe.Pointer(&memory[0])), controlStop)
	own := (*properties)(unsafe.Pointer(&memory[0]))
	return int64(own.lost) + int64(own.realLost)
}

// Start zaczyna słuchać. `system` to flagi zdarzeń jądra, a `sources` zwykli dostawcy. `hear` działa w jednym wątku.
func Start(name string, id syscall.GUID, system uint32, sources []Source, hear func(Event)) (*Session, error) {
	text, _ := syscall.UTF16PtrFromString(name)
	s := &Session{name: text, system: system, guid: id, finished: make(chan struct{})}
	begin := func() uintptr {
		memory := s.properties()
		code, _, _ := startTrace.Call(uintptr(unsafe.Pointer(&s.handle)), uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(&memory[0])))
		return code
	}
	code := begin()
	if code == alreadyThere { // została po procesie, który ktoś zabił
		s.end()
		code = begin()
	}
	if code == denied {
		return nil, ErrDenied
	}
	if code != 0 {
		return nil, fmt.Errorf("Windows didn't start delivering events: %w", syscall.Errno(code))
	}
	for _, source := range sources {
		wanted := make([]byte, 4+2*len(source.Events))
		wanted[0] = 1
		*(*uint16)(unsafe.Pointer(&wanted[2])) = uint16(len(source.Events))
		for i, id := range source.Events {
			*(*uint16)(unsafe.Pointer(&wanted[4+2*i])) = id
		}
		filter := descriptor{unsafe.Pointer(&wanted[0]), uint32(len(wanted)), filterByID}
		settings := parameters{version: 2, filters: unsafe.Pointer(&filter), count: 1}
		code, _, _ := enableTrace.Call(uintptr(s.handle), uintptr(unsafe.Pointer(&source.Provider)), enable, information, uintptr(source.Keywords), 0, 0, uintptr(unsafe.Pointer(&settings)))
		runtime.KeepAlive(wanted)
		if code != 0 {
			s.end()
			if code == denied {
				return nil, ErrDenied
			}
			return nil, fmt.Errorf("Windows didn't turn on events: %w", syscall.Errno(code))
		}
	}
	opened := logfile{logger: text, mode: realTime | recordMode | rawTime}
	opened.record = syscall.NewCallback(func(event *record) uintptr {
		one := Event{Provider: event.provider, ID: event.id, Op: event.op, Process: event.process, Ticks: event.stamp}
		if event.length > 0 && event.data != nil {
			one.Data = unsafe.Slice((*byte)(event.data), event.length)
		}
		hear(one)
		return 0
	})
	handle, _, err := openTrace.Call(uintptr(unsafe.Pointer(&opened)))
	if handle == ^uintptr(0) {
		s.end()
		return nil, fmt.Errorf("Windows didn't deliver events: %w", err)
	}
	s.consumer = handle
	go func() {
		runtime.LockOSThread()
		processTrace.Call(uintptr(unsafe.Pointer(&handle)), 1, 0, 0)
		close(s.finished)
	}()
	return s, nil
}

// Stop kończy sesję i czeka na ostatnie zdarzenia. Zwraca liczbę tych, których system nie zdążył oddać.
func (s *Session) Stop() (int64, error) {
	lost := s.end()
	closeTrace.Call(s.consumer)
	select {
	case <-s.finished:
		return lost, nil
	case <-time.After(5 * time.Second):
		return lost, errors.New("Windows didn't finish delivering events")
	}
}
