package frames

import (
	"encoding/binary"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"blackbox/internal/etw"
)

// Supported: Windows podaje klatki każdej gry.
const Supported = true

const (
	sessionName  = "Blackbox FPS"
	presentStart = 42  // DXGI Present
	presentMPO   = 55  // to samo na nowszej drodze
	present9     = 1   // Direct3D 9
	presentInfo  = 184 // jądro grafiki, dla Vulkana i OpenGL
	presentTest  = 1   // próba bez pokazania klatki
	keepFrames   = 4_000_000
	lookEvery    = 3 * time.Second
	endedAfter   = 8 * time.Second
)

var (
	dxgi    = syscall.GUID{Data1: 0xca11c036, Data2: 0x0102, Data3: 0x4a2d, Data4: [8]byte{0xa6, 0xad, 0xf0, 0x3c, 0xfe, 0xd5, 0xd3, 0xc9}}
	d3d9    = syscall.GUID{Data1: 0x783aca0a, Data2: 0x790e, Data3: 0x4d7f, Data4: [8]byte{0x84, 0x51, 0xaa, 0x85, 0x05, 0x11, 0xc6, 0xb9}}
	kernel  = syscall.GUID{Data1: 0x802ec45a, Data2: 0x1e99, Data3: 0x4b83, Data4: [8]byte{0x99, 0x20, 0x87, 0xc9, 0x82, 0x77, 0xba, 0x9d}}
	ownGUID = syscall.GUID{Data1: 0x6b1bb0c2, Data2: 0x2f5d, Data3: 0x4d6e, Data4: [8]byte{0x9a, 0x41, 0x42, 0x6c, 0x61, 0x63, 0x6b, 0x62}}

	kernel32 = syscall.NewLazyDLL("kernel32.dll")
)

// key to jedno okno jednej gry, bo program potrafi rysować w kilku naraz.
type key struct {
	process uint32
	chain   uint64 // zero dla jądra i Direct3D 9
	kernel  bool
}

type stream struct {
	name    string
	moments []int64 // tyknięcia
	last    time.Time
}

type counter struct {
	mutex   sync.Mutex
	streams map[key]*stream
	name    func(uint32) string
}

func (c *counter) hear(event etw.Event) {
	one := key{process: event.Process}
	switch {
	case event.Provider == dxgi && len(event.Data) >= 12:
		if binary.LittleEndian.Uint32(event.Data[8:])&presentTest != 0 {
			return
		}
		one.chain = binary.LittleEndian.Uint64(event.Data)
	case event.Provider == d3d9 && len(event.Data) >= 8:
		one.chain = binary.LittleEndian.Uint64(event.Data)
	case event.Provider == kernel:
		one.kernel = true
	default:
		return
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	found := c.streams[one]
	if found == nil {
		found = &stream{name: c.name(event.Process)}
		c.streams[one] = found
	}
	if len(found.moments) < keepFrames {
		found.moments = append(found.moments, event.Ticks)
	}
	found.last = time.Now()
}

// take wyjmuje programy, które przestały rysować, albo wszystkie. Dla każdego zostaje najbogatszy strumień,
// a ten z jądra tylko wtedy, gdy gra nie używa DXGI ani Direct3D 9.
func (c *counter) take(all bool, clock etw.Clock) []*Session {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	latest := map[uint32]time.Time{}
	for one, stream := range c.streams {
		if stream.last.After(latest[one.process]) {
			latest[one.process] = stream.last
		}
	}
	best := map[uint32]key{}
	for one, stream := range c.streams {
		if !all && time.Since(latest[one.process]) < endedAfter {
			continue
		}
		before, seen := best[one.process]
		if !seen || before.kernel && !one.kernel && len(stream.moments) > leastFrames || before.kernel == one.kernel && len(stream.moments) > len(c.streams[before].moments) {
			best[one.process] = one
		}
	}
	sessions := []*Session{}
	for process, one := range best {
		stream := c.streams[one]
		moments := make([]time.Duration, len(stream.moments))
		for i, ticks := range stream.moments {
			moments[i] = clock.Length(ticks - clock.Zero)
		}
		if session := Analyze(stream.name, clock.Start, moments); session != nil && stream.name != "" && !strings.EqualFold(stream.name, "dwm.exe") {
			session.Source = "ETW"
			sessions = append(sessions, session)
		}
		for other := range c.streams {
			if other.process == process {
				delete(c.streams, other)
			}
		}
	}
	return sessions
}

// Run słucha do zamknięcia `stop` i oddaje każdą skończoną grę. `alive` jest wołane co parę sekund, fałsz kończy pracę.
func Run(stop <-chan struct{}, done func(*Session), alive func() bool) error {
	clock := etw.NewClock()
	counter := &counter{streams: map[key]*stream{}, name: processName}
	session, err := etw.Start(sessionName, ownGUID, 0, []etw.Source{
		{Provider: dxgi, Events: []uint16{presentStart, presentMPO}},
		{Provider: d3d9, Events: []uint16{present9}},
		{Provider: kernel, Keywords: 1, Events: []uint16{presentInfo}},
	}, counter.hear)
	if err != nil {
		return err
	}
	ticker := time.NewTicker(lookEvery)
	defer ticker.Stop()
	for running := true; running; {
		select {
		case <-stop:
			running = false
		case <-ticker.C:
			for _, session := range counter.take(false, clock) {
				done(session)
			}
			running = alive()
		}
	}
	lost, err := session.Stop()
	for _, session := range counter.take(true, clock) {
		session.Lost = lost
		done(session)
	}
	return err
}

func processName(id uint32) string {
	handle, _, _ := kernel32.NewProc("OpenProcess").Call(0x1000, 0, uintptr(id)) // sama nazwa, bez dostępu do pamięci gry
	if handle == 0 {
		return ""
	}
	defer syscall.CloseHandle(syscall.Handle(handle))
	var path [1024]uint16
	size := uint32(len(path))
	if ok, _, _ := kernel32.NewProc("QueryFullProcessImageNameW").Call(handle, 0, uintptr(unsafe.Pointer(&path[0])), uintptr(unsafe.Pointer(&size))); ok == 0 {
		return ""
	}
	full := syscall.UTF16ToString(path[:size])
	return full[strings.LastIndexByte(full, '\\')+1:]
}

// Denied mówi, czy błąd oznacza brak uprawnień.
func Denied(err error) bool { return err == etw.ErrDenied }

const groupSID = "S-1-5-32-559" // Użytkownicy dzienników wydajności

var netapi = syscall.NewLazyDLL("netapi32.dll")

// Allow dopisuje konto do grupy, której Windows pozwala słuchać takich zdarzeń bez administratora. Działa po ponownym zalogowaniu.
func Allow(user string, on bool) error {
	own, err := syscall.StringToSid(user)
	if err != nil {
		return err
	}
	group, err := syscall.StringToSid(groupSID)
	if err != nil {
		return err
	}
	name, _, _, err := group.LookupAccount("") // nazwa grupy zależy od języka Windowsa
	if err != nil {
		return err
	}
	wide, _ := syscall.UTF16PtrFromString(name)
	call := "NetLocalGroupAddMembers"
	if !on {
		call = "NetLocalGroupDelMembers"
	}
	member := struct{ sid *syscall.SID }{own}
	const already, absent = 1378, 1377
	if code, _, _ := netapi.NewProc(call).Call(0, uintptr(unsafe.Pointer(wide)), 0, uintptr(unsafe.Pointer(&member)), 1); code != 0 && code != already && code != absent {
		return syscall.Errno(code)
	}
	return nil
}
