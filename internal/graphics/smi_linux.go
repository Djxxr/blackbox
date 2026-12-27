package graphics

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// NVIDIA gives nothing through the kernel. The only way without its library is nvidia-smi, a part of the driver.
//
// On a desktop one process gives a result every 2 seconds. In a laptop such asking wouldn't let the card fall asleep, so Blackbox
// asks rarely, only when the card isn't asleep, and leaves it alone after a moment of idling.

const (
	smiEvery   = 2 * time.Second
	smiStale   = 15 * time.Second
	smiFirst   = 3 * time.Second // this long may be waited for the first result
	smiRetry   = 5 * time.Minute
	smiUnused  = time.Minute // nobody asks, so the process ends
	laptopAsk  = 10 * time.Second
	laptopRest = time.Minute
	idleAsks   = 3
	smiFields  = "utilization.gpu,temperature.gpu,fan.speed,power.draw,clocks.gr,memory.used,clocks_throttle_reasons.active"
)

type smiReader struct {
	mutex   sync.Mutex
	state   State
	known   bool
	at      time.Time // when the result came
	asked   time.Time // when someone asked for it
	next    time.Time // don't try earlier
	idle    int
	running bool
	first   chan struct{}
}

var smi smiReader

// smiPath looks only in folders the administrator writes to, because the service runs with its rights.
func smiPath() string {
	for _, path := range []string{"/usr/bin/nvidia-smi", "/usr/local/bin/nvidia-smi", "/opt/bin/nvidia-smi", "/run/current-system/sw/bin/nvidia-smi"} {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

func (s *smiReader) read(bus string) (State, bool) {
	if Portable() {
		return s.readLaptop(bus)
	}
	s.mutex.Lock()
	s.asked = time.Now()
	if !s.running && time.Now().After(s.next) {
		if path := smiPath(); path != "" {
			s.running, s.first = true, make(chan struct{})
			go s.stream(path, bus, s.first)
		} else {
			s.next = time.Now().Add(smiRetry)
		}
	}
	first, waiting := s.first, s.running && !s.known
	s.mutex.Unlock()
	if waiting {
		select {
		case <-first:
		case <-time.After(smiFirst):
		}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.state, s.known && time.Since(s.at) < smiStale
}

func (s *smiReader) stream(path, bus string, first chan struct{}) {
	// Pdeathsig kills the process together with the thread that started it, so this thread has to stay until the end.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	command := exec.Command(path, "--query-gpu="+smiFields, "--format=csv,noheader,nounits", "-i", bus, "-l", strconv.Itoa(int(smiEvery.Seconds())))
	command.Env = append(os.Environ(), "LC_ALL=C")
	command.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	once := sync.OnceFunc(func() { close(first) })
	defer func() {
		s.mutex.Lock()
		s.running, s.known, s.next = false, false, time.Now().Add(smiRetry)
		if time.Since(s.asked) > smiUnused {
			s.next = time.Time{} // it ended because nobody asked, not because of an error
		}
		s.mutex.Unlock()
		once()
	}()
	output, err := command.StdoutPipe()
	if err != nil || command.Start() != nil {
		return
	}
	defer command.Wait()
	defer command.Process.Kill()
	for lines := bufio.NewScanner(output); lines.Scan(); {
		state, ok := parseSMI(lines.Text())
		s.mutex.Lock()
		if ok {
			s.state, s.known, s.at = state, true, time.Now()
		}
		unused := time.Since(s.asked) > smiUnused
		s.mutex.Unlock()
		once()
		if unused {
			return
		}
	}
}

func (s *smiReader) readLaptop(bus string) (State, bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if time.Now().Before(s.next) {
		return s.state, s.known
	}
	path := smiPath()
	if path == "" {
		s.next, s.known = time.Now().Add(smiRetry), false
		return State{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), smiFirst)
	defer cancel()
	command := exec.CommandContext(ctx, path, "--query-gpu="+smiFields, "--format=csv,noheader,nounits", "-i", bus)
	command.Env = append(os.Environ(), "LC_ALL=C")
	output, err := command.Output()
	state, ok := parseSMI(string(output))
	if err != nil || !ok {
		s.next, s.known = time.Now().Add(smiRetry), false
		return State{}, false
	}
	s.state, s.known, s.next = state, true, time.Now().Add(laptopAsk)
	if s.idle++; state.Load > 0 {
		s.idle = 0
	}
	if s.idle >= idleAsks {
		s.state, s.next = State{}, time.Now().Add(laptopRest)
	}
	return s.state, true
}

// parseSMI reads a row from nvidia-smi. What the card doesn't give stands in square brackets, e.g. "[N/A]".
func parseSMI(line string) (State, bool) {
	fields := strings.Split(strings.TrimSpace(line), ",")
	if len(fields) < 6 {
		return State{}, false
	}
	number := func(i int) float64 {
		value, _ := strconv.ParseFloat(strings.TrimSpace(fields[i]), 64)
		return value
	}
	load, err := strconv.ParseFloat(strings.TrimSpace(fields[0]), 64)
	state := State{Load: min(load, 100), Temperature: number(1), Fan: number(2), FanPercent: !strings.Contains(fields[2], "["), Power: number(3), Clock: number(4), MemoryUsed: number(5)}
	if len(fields) > 6 {
		const thermal = 0x20 | 0x40 // reasons for slowing clocks in NVML: temperature
		reasons, failed := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(fields[6]), "0x"), 16, 64)
		state.Throttled = failed == nil && reasons&thermal != 0
	}
	return state, err == nil
}
