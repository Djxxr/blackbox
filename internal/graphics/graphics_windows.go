package graphics

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"blackbox/internal/pdh"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	nvml     = syscall.NewLazyDLL(filepath.Join(system32(), "nvml.dll"))

	getSystemDirectory   = kernel32.NewProc("GetSystemDirectoryW")
	getSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
	enumAdapters         = gdi32.NewProc("D3DKMTEnumAdapters2")
	queryAdapter         = gdi32.NewProc("D3DKMTQueryAdapterInfo")
)

const (
	noBattery = 128

	askSegments = 3      // KMTQAITYPE_GETSEGMENTSIZE
	askRegistry = 8      // KMTQAITYPE_ADAPTERREGISTRYINFO
	askType     = 15     // KMTQAITYPE_ADAPTERTYPE
	askPerf     = 62     // KMTQAITYPE_ADAPTERPERFDATA
	software    = 1 << 2 // bity z D3DKMT_ADAPTERTYPE
	hybridOwn   = 1 << 4 // the dedicated one in a laptop with two cards
	hybridIn    = 1 << 5 // the integrated one in such a laptop
	pretend     = 1 << 6 // only a virtual screen, no card

	thermal = 0x20 | 0x40 // reasons for slowing clocks in NVML: temperature
)

func system32() string {
	var path [syscall.MAX_PATH]uint16
	getSystemDirectory.Call(uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	return syscall.UTF16ToString(path[:])
}

// Battery says whether Windows sees a battery. A UPS connected over USB is one too.
var Battery = sync.OnceValue(func() bool {
	power := struct {
		line, battery, percent, saver uint8
		left, full                    uint32
	}{}
	getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&power)))
	return power.battery != noBattery
})

// Portable says whether this is a laptop where the card may sleep. It doesn't apply to a desktop with a UPS.
var Portable = sync.OnceValue(func() bool {
	const desktop, workstation = 1, 3
	role := syscall.NewLazyDLL(filepath.Join(system32(), "powrprof.dll")).NewProc("PowerDeterminePlatformRole")
	if !Battery() || role.Find() != nil {
		return Battery()
	}
	kind, _, _ := role.Call()
	return kind != desktop && kind != workstation
})

type adapterInfo struct {
	handle    uint32
	low       uint32
	high      int32
	sources   uint32
	preferred int32
}

func ask(handle, kind uint32, answer unsafe.Pointer, size uintptr) bool {
	query := struct {
		handle, kind uint32
		data         unsafe.Pointer
		size         uint32
	}{handle, kind, answer, uint32(size)}
	status, _, _ := queryAdapter.Call(uintptr(unsafe.Pointer(&query)))
	return status == 0
}

// listed returns the cards from the strongest. The list doesn't change while running, so it is read once.
var listed = sync.OnceValue(func() []Card {
	if enumAdapters.Find() != nil || queryAdapter.Find() != nil {
		return nil
	}
	var list struct {
		count    uint32
		adapters *adapterInfo
	}
	if status, _, _ := enumAdapters.Call(uintptr(unsafe.Pointer(&list))); status != 0 || list.count == 0 || list.count > 64 {
		return nil
	}
	adapters := make([]adapterInfo, list.count)
	list.adapters = &adapters[0]
	if status, _, _ := enumAdapters.Call(uintptr(unsafe.Pointer(&list))); status != 0 {
		return nil
	}
	var cards []Card
	seen := map[string]bool{}
	for _, adapter := range adapters[:min(int(list.count), len(adapters))] {
		id := luid(adapter.high, adapter.low)
		var kind uint32
		if seen[id] || !ask(adapter.handle, askType, unsafe.Pointer(&kind), 4) || kind&(software|pretend) != 0 {
			continue
		}
		seen[id] = true
		var registry struct{ adapter, bios, dac, chip [260]uint16 }
		var memory struct{ dedicated, system, shared uint64 }
		ask(adapter.handle, askRegistry, unsafe.Pointer(&registry), unsafe.Sizeof(registry))
		ask(adapter.handle, askSegments, unsafe.Pointer(&memory), unsafe.Sizeof(memory))
		name := strings.TrimSpace(syscall.UTF16ToString(registry.adapter[:]))
		if name == "" || strings.Contains(name, "Basic Render") {
			continue
		}
		cards = append(cards, Card{Name: name, Memory: memory.dedicated, Inside: kind&hybridIn != 0 || kind&hybridOwn == 0 && Inside(name), id: id, handle: adapter.handle})
	}
	return strongest(cards)
})

// Reader measures the main card. For NVIDIA in a desktop it asks the driver, and in other
// cases it uses Windows counters, which don't wake a sleeping card in a laptop.
type Reader struct {
	device uintptr
	load   *pdh.Counter
}

func NewReader() *Reader {
	return &Reader{device: openDevice(), load: pdh.New(`\GPU Engine(*)\Utilization Percentage`)}
}

func openDevice() uintptr {
	if Portable() || nvml.Load() != nil {
		return 0
	}
	start, handle := nvml.NewProc("nvmlInit_v2"), nvml.NewProc("nvmlDeviceGetHandleByIndex_v2")
	if start.Find() != nil || handle.Find() != nil {
		return 0
	}
	if code, _, _ := start.Call(); code != 0 {
		return 0
	}
	wanted := ""
	if at := slices.IndexFunc(listed(), func(card Card) bool { return nvidia(card.Name) }); at >= 0 {
		wanted = strings.ToLower(strings.TrimPrefix(listed()[at].Name, "NVIDIA "))
	}
	var first uintptr
	describe := nvml.NewProc("nvmlDeviceGetName")
	for index := range uintptr(8) {
		var device uintptr
		if code, _, _ := handle.Call(index, uintptr(unsafe.Pointer(&device))); code != 0 {
			break
		}
		if first == 0 {
			first = device
		}
		var name [96]byte
		if wanted == "" || describe.Find() != nil {
			break
		}
		if code, _, _ := describe.Call(device, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name))); code != 0 {
			continue
		}
		text, _, _ := strings.Cut(string(name[:]), "\x00")
		if strings.TrimPrefix(strings.ToLower(text), "nvidia ") == wanted {
			return device
		}
	}
	return first
}

// Main says whether the main card is measured by the NVIDIA driver. It knows only its own cards.
func (r *Reader) Main() bool {
	cards := Cards()
	return r.device != 0 && (len(cards) == 0 || nvidia(cards[0].Name))
}

// Driven returns the state of the card whose fans can be controlled, even when the main one is another.
func (r *Reader) Driven() (State, bool) {
	if r.device == 0 {
		return State{}, false
	}
	return r.readDevice(true)
}

// Read returns the state of the main card. A full reading also asks for things that aren't needed every two seconds.
func (r *Reader) Read(full bool) (State, bool) {
	if r.Main() {
		return r.readDevice(full)
	}
	cards := Cards()
	if len(cards) == 0 {
		return State{}, false
	}
	counters, ok := r.load.Read()
	if !ok {
		return State{}, false
	}
	state := State{Load: loads(counters)[cards[0].id]}
	if state.Load == 0 && Portable() {
		return state, true // the card is probably asleep, and asking for the temperature could wake it up
	}
	var perf struct {
		index                                                  uint32
		memoryClock, memoryMost, memoryOC, memoryBus, pcieRate uint64
		fan, power, temperature                                uint32
		override                                               uint8
	}
	if ask(cards[0].handle, askPerf, unsafe.Pointer(&perf), unsafe.Sizeof(perf)) {
		if degrees := float64(perf.temperature) / 10; degrees > 0 && degrees < 150 {
			state.Temperature = degrees
		}
		if perf.fan < 20_000 {
			state.Fan = float64(perf.fan)
		}
	}
	return state, true
}

func (r *Reader) readDevice(full bool) (State, bool) {
	number := func(name string, before ...uintptr) (float64, bool) {
		procedure := nvml.NewProc(name)
		if procedure.Find() != nil {
			return 0, false
		}
		var value uint32
		code, _, _ := procedure.Call(append(append([]uintptr{r.device}, before...), uintptr(unsafe.Pointer(&value)))...)
		return float64(value), code == 0
	}
	var state State
	var usage struct{ card, memory uint32 }
	if code, _, _ := nvml.NewProc("nvmlDeviceGetUtilizationRates").Call(r.device, uintptr(unsafe.Pointer(&usage))); code != 0 {
		return state, false
	}
	state.Load = float64(min(usage.card, 100))
	state.Temperature, _ = number("nvmlDeviceGetTemperature", 0)
	if !full {
		return state, true
	}
	state.Fan, state.FanPercent = number("nvmlDeviceGetFanSpeed")
	if milliwatts, ok := number("nvmlDeviceGetPowerUsage"); ok {
		state.Power = milliwatts / 1000
	}
	state.Clock, _ = number("nvmlDeviceGetClockInfo", 0)
	var memory struct{ total, free, used uint64 }
	if code, _, _ := nvml.NewProc("nvmlDeviceGetMemoryInfo").Call(r.device, uintptr(unsafe.Pointer(&memory))); code == 0 {
		state.MemoryUsed = float64(memory.used >> 20)
	}
	if reasons := nvml.NewProc("nvmlDeviceGetCurrentClocksThrottleReasons"); reasons.Find() == nil {
		var bits uint64
		code, _, _ := reasons.Call(r.device, uintptr(unsafe.Pointer(&bits)))
		state.Throttled = code == 0 && bits&thermal != 0
	}
	return state, true
}
