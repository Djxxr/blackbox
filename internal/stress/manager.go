package stress

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"blackbox/internal/sensors"
)

const (
	file        = "stability.json"
	mostResults = 12

	pulseEvery  = 5 * time.Second
	quitWait    = 5 * time.Second
	hotInRow    = 3
	cpuLimit    = 98 // °C; Ryzen 7000 reaches 95 by design, and above that only emergency slowing down is left
	gpuLimit    = 92
	windowFirst = 25 * time.Second
	windowGap   = 20 * time.Second

	leaveFree   = 1536 // MB for the system and open programs
	leastMemory = 256
	mostKept    = 20
)

type Outcome string

const (
	Passed      Outcome = "passed"
	Failed      Outcome = "failed"
	Stopped     Outcome = "stopped"
	Hot         Outcome = "hot"
	Crashed     Outcome = "crashed"
	Interrupted Outcome = "interrupted"
	Empty       Outcome = "empty"
)

type Fault struct {
	Phase string    `json:"phase"`
	Core  int       `json:"core"`
	Text  string    `json:"text"`
	Count int       `json:"count"`
	At    time.Time `json:"at"`
}

type Result struct {
	Started  time.Time `json:"started"`
	Pulse    time.Time `json:"pulse"`
	Parts    []Part    `json:"parts"`
	Minutes  int       `json:"minutes"`
	Phases   []Phase   `json:"phases"`
	Phase    int       `json:"phase"`
	PhaseAt  time.Time `json:"phaseAt"`
	Outcome  Outcome   `json:"outcome"` // empty while running
	Faults   []Fault   `json:"faults"`
	MaxCPU   float64   `json:"maxCpu"` // °C, zero when not known
	MaxGPU   float64   `json:"maxGpu"`
	Low12    float64   `json:"low12"`
	Idle12   float64   `json:"idle12"`
	Memory   int       `json:"memory"`  // MB checked in the RAM stage
	Total    int       `json:"total"`   // MB of all RAM
	Checked  int64     `json:"checked"` // MB checked in total, counting repeats
	Checks   int64     `json:"checks"`
	Card     string    `json:"card"`
	Frames   int64     `json:"frames"`
	Notes    []string  `json:"notes"`
	Hardware int       `json:"hardware"`
}

type Screen struct {
	Card     string `json:"card"`
	Software bool   `json:"software"`
	Frames   int64  `json:"frames"`
	Wrong    int    `json:"wrong"`
	Lost     bool   `json:"lost"`
	Problem  string `json:"problem"`
}

type System struct {
	Launch   func(work string, megabytes, seconds int) *exec.Cmd
	Memory   func() (total, free int)
	Booted   func() time.Time
	Sensors  func() ([]sensors.Reading, time.Time)
	Hurry    func(bool)
	Hardware func(from, to time.Time) (bad, fixed int)
	Finished func(result Result, now bool)
}

type Manager struct {
	system System
	path   string

	mutex   sync.Mutex
	current *Result
	results []Result
	core    int
	seen    time.Time
	screen  Screen
	cancel  chan struct{}
	done    chan struct{}
}

type saved struct {
	Current *Result  `json:"current"`
	Results []Result `json:"results"`
}

func Open(directory string, system System) (*Manager, error) {
	manager := &Manager{system: system, path: filepath.Join(directory, file), core: -1}
	content, err := os.ReadFile(manager.path)
	if errors.Is(err, fs.ErrNotExist) {
		return manager, nil
	}
	var state saved
	if err == nil {
		err = json.Unmarshal(content, &state)
	}
	if err != nil {
		return manager, err
	}
	manager.results = state.Results
	if broken := state.Current; broken != nil {
		silent := broken.Outcome != ""
		switch {
		case silent:
		case system.Booted().After(broken.Pulse):
			broken.Outcome = Crashed
		default:
			broken.Outcome = Interrupted
		}
		manager.keep(*broken)
		err = manager.save()
		if system.Finished != nil && !silent {
			go system.Finished(*broken, false)
		}
	}
	return manager, err
}

func (m *Manager) keep(result Result) {
	m.results = append([]Result{result}, m.results...)
	m.results = m.results[:min(len(m.results), mostResults)]
}

type Status struct {
	Current *Result  `json:"current"`
	Core    int      `json:"core"`
	Results []Result `json:"results"`
}

func (m *Manager) Status() Status {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	status := Status{Core: m.core, Results: append([]Result{}, m.results...)}
	if m.current != nil {
		copied := *m.current
		copied.Phases, copied.Faults, copied.Notes = slices.Clone(copied.Phases), slices.Clone(copied.Faults), slices.Clone(copied.Notes)
		status.Current = &copied
	}
	return status
}

func (m *Manager) Start(parts []Part, minutes int) error {
	phases, err := Plan(parts, minutes)
	if err != nil {
		return err
	}
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.current != nil {
		return errors.New("a test is already running")
	}
	now := time.Now()
	m.current = &Result{Started: now, Pulse: now, PhaseAt: now, Parts: parts, Minutes: minutes, Phases: phases, Faults: []Fault{}, Notes: []string{}}
	m.cancel, m.done, m.core, m.screen, m.seen = make(chan struct{}), make(chan struct{}), -1, Screen{}, time.Time{}
	if err := m.save(); err != nil {
		m.current = nil
		return err
	}
	m.system.Hurry(true)
	go m.run(m.current, m.cancel, m.done)
	return nil
}

func (m *Manager) Stop() {
	m.mutex.Lock()
	cancel, done := m.cancel, m.done
	m.cancel = nil
	m.mutex.Unlock()
	if cancel != nil {
		close(cancel)
	}
	if done != nil {
		<-done
	}
}

func (m *Manager) Report(screen Screen) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.current == nil || !m.current.Phases[m.current.Phase].Window {
		return
	}
	m.seen = time.Now()
	if len(screen.Card) > 200 {
		screen.Card = screen.Card[:200]
	}
	if screen.Wrong > m.screen.Wrong {
		m.fault(-1, "The GPU computed the same frame differently", screen.Wrong-m.screen.Wrong)
	}
	if screen.Lost && !m.screen.Lost {
		m.fault(-1, "The card stopped responding and the GPU driver had to reset it", 1)
	}
	m.current.Card = screen.Card
	m.current.Frames = max(m.current.Frames, screen.Frames)
	m.screen = screen
}

func (m *Manager) fault(core int, text string, count int) {
	phase := m.current.Phases[m.current.Phase].ID
	for i := range m.current.Faults {
		if known := &m.current.Faults[i]; known.Phase == phase && known.Core == core && known.Text == text {
			known.Count += count
			return
		}
	}
	if len(m.current.Faults) < mostKept {
		m.current.Faults = append(m.current.Faults, Fault{phase, core, text, count, time.Now()})
	}
}

func (m *Manager) note(text string) {
	if !slices.Contains(m.current.Notes, text) {
		m.current.Notes = append(m.current.Notes, text)
	}
}

func (m *Manager) run(result *Result, cancel, done chan struct{}) {
	defer close(done)
	outcome := Passed
	readings, _ := m.system.Sensors()
	m.mutex.Lock()
	result.Idle12 = rail12(readings)
	if _, known := sensors.Hottest(readings, sensors.CPU); !known && slices.Contains(result.Parts, CPU) {
		m.note("The CPU temperature is unknown, so the test couldn't watch it. The CPU slows down or turns off by itself if needed.")
	}
	m.mutex.Unlock()
	for i := range result.Phases {
		m.mutex.Lock()
		result.Phase, result.PhaseAt, m.core, m.seen, m.screen = i, time.Now(), -1, time.Time{}, Screen{}
		before := len(result.Faults)
		m.save()
		m.mutex.Unlock()

		end := m.phase(result, &result.Phases[i], cancel)

		m.mutex.Lock()
		if len(result.Faults) > before {
			result.Phases[i].Outcome, outcome = "bad", Failed
		} else if result.Phases[i].Outcome == "" && end == "" {
			result.Phases[i].Outcome = "done"
			if result.Phases[i].Window && m.screen.Frames == 0 {
				m.windowGone(&result.Phases[i], time.Time{})
				if result.Phases[i].work == workAwake {
					result.Phases[i].Outcome = "skipped"
				}
			}
		}
		m.mutex.Unlock()
		if end != "" {
			if outcome != Failed || end == Hot {
				outcome = end
			}
			break
		}
	}
	if outcome == Passed && !slices.ContainsFunc(result.Phases, func(phase Phase) bool { return phase.Outcome == "done" }) {
		outcome = Empty
	}
	m.system.Hurry(false)
	m.mutex.Lock()
	result.Outcome, result.Pulse = outcome, time.Now()
	m.save()
	m.mutex.Unlock()
	hardware, corrected := 0, 0
	if outcome != Stopped && outcome != Empty {
		hardware, corrected = m.system.Hardware(result.Started, result.Pulse)
	}
	m.mutex.Lock()
	result.Hardware = hardware
	if corrected > 0 {
		m.note(fmt.Sprintf("The system also recorded corrected hardware errors: %d. Single ones are harmless, but many at once with an overclocked CPU are a warning sign.", corrected))
	}
	if hardware > 0 && outcome != Hot {
		outcome = Failed
	}
	result.Outcome = outcome
	finished := *result
	m.keep(finished)
	m.current, m.cancel = nil, nil
	if err := m.save(); err != nil {
		log.Printf("Stability test: %v", err)
	}
	m.mutex.Unlock()
	if m.system.Finished != nil && outcome != Stopped && outcome != Empty {
		m.system.Finished(finished, true)
	}
}

func (m *Manager) phase(result *Result, phase *Phase, cancel chan struct{}) Outcome {
	megabytes := 0
	if phase.work == workMemory || phase.work == workMixed {
		total, free := m.system.Memory()
		megabytes = free - max(leaveFree, total/10)
		if phase.work == workMixed {
			megabytes /= 2
		}
		m.mutex.Lock()
		result.Total = total
		if megabytes < leastMemory {
			m.note(fmt.Sprintf("RAM: only %d MB was free, too little for the test. Close programs and try again.", free))
			phase.Outcome = "skipped"
			m.mutex.Unlock()
			return ""
		}
		result.Memory = max(result.Memory, megabytes)
		m.mutex.Unlock()
	}
	command := m.system.Launch(phase.work, megabytes, max(5, int(phase.Length.Seconds())/max(1, runtime.NumCPU())))
	input, err := command.StdinPipe()
	var output io.Reader
	if err == nil {
		output, err = command.StdoutPipe()
	}
	var complaints strings.Builder
	command.Stderr = &limited{&complaints}
	if err == nil {
		err = command.Start()
	}
	if err != nil {
		m.mutex.Lock()
		m.note("The load couldn't be started: " + err.Error())
		phase.Outcome = "skipped"
		m.mutex.Unlock()
		return ""
	}
	exited := make(chan struct{})
	go func() {
		m.listen(result, output)
		command.Wait()
		close(exited)
	}()
	defer func() {
		input.Close()
		select {
		case <-exited:
		case <-time.After(quitWait):
			command.Process.Kill()
			<-exited
		}
	}()

	started, saved := time.Now(), time.Now()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	hot, last := 0, time.Time{}
	for time.Since(started) < phase.Length {
		select {
		case <-cancel:
			return Stopped
		case <-exited:
			m.mutex.Lock()
			defer m.mutex.Unlock()
			if text := complaints.String(); strings.Contains(text, "out of memory") || strings.Contains(text, "cannot allocate") {
				m.note("The system didn't give the test as much RAM as it showed as free, so this stage was skipped.")
				phase.Outcome = "skipped"
			} else {
				m.fault(-1, "The load process ended suddenly", 1)
			}
			return ""
		case <-ticker.C:
		}
		readings, at := m.system.Sensors()
		m.mutex.Lock()
		if at.After(last) {
			last = at
			if m.warm(result, readings) {
				hot++
			} else {
				hot = 0
			}
		}
		if time.Since(saved) >= pulseEvery {
			saved = time.Now()
			result.Pulse = saved
			if err := m.save(); err != nil {
				log.Printf("Stability test: %v", err)
			}
		}
		over := phase.Window && m.windowGone(phase, started)
		m.mutex.Unlock()
		if hot >= hotInRow {
			return Hot
		}
		if over {
			return ""
		}
	}
	return ""
}

func (m *Manager) windowGone(phase *Phase, started time.Time) bool {
	alone := phase.work == workAwake
	switch {
	case m.screen.Lost:
		return alone
	case m.screen.Software:
		m.note("The browser isn't using the graphics card, so the GPU wasn't checked.")
	case m.screen.Problem != "":
		m.note("The GPU wasn't checked: " + m.screen.Problem)
	case m.screen.Frames == 0 && time.Since(started) > windowFirst:
		m.note("The GPU wasn't checked, because the Blackbox window was closed or the card didn't start.")
	case !m.seen.IsZero() && time.Since(m.seen) > windowGap:
		m.note("The GPU test ended early because the Blackbox window was closed.")
		if alone {
			phase.Outcome = "done"
		}
		return alone
	default:
		return false
	}
	if alone {
		phase.Outcome = "skipped"
	}
	return alone
}

func (m *Manager) warm(result *Result, readings []sensors.Reading) bool {
	cpu, _ := sensors.Hottest(readings, sensors.CPU)
	gpu, _ := sensors.Hottest(readings, sensors.GPU)
	result.MaxCPU, result.MaxGPU = max(result.MaxCPU, cpu.Value), max(result.MaxGPU, gpu.Value)
	if volts := rail12(readings); volts > 0 && (result.Low12 == 0 || volts < result.Low12) {
		result.Low12 = volts
	}
	return cpu.Value >= cpuLimit || gpu.Value >= gpuLimit
}

func rail12(readings []sensors.Reading) float64 {
	for _, reading := range readings {
		if least, most, known := reading.Rail(); known && least < 12 && most > 12 {
			return math.Round(reading.Value*1000) / 1000
		}
	}
	return 0
}

func (m *Manager) listen(result *Result, output io.Reader) {
	lines := bufio.NewScanner(output)
	checks, megabytes := int64(0), int64(0)
	for lines.Scan() {
		var line report
		if json.Unmarshal(lines.Bytes(), &line) != nil {
			continue
		}
		m.mutex.Lock()
		if line.Fault != "" {
			m.fault(line.Core, line.Fault, 1)
		} else {
			m.core = line.Core
			result.Checks += line.Checks - checks
			result.Checked += line.MB - megabytes
			checks, megabytes = line.Checks, line.MB
		}
		m.mutex.Unlock()
	}
}

type limited struct{ text *strings.Builder }

func (l *limited) Write(data []byte) (int, error) {
	if l.text.Len() < 8192 {
		l.text.Write(data)
	}
	return len(data), nil
}

func (m *Manager) save() error {
	content, err := json.Marshal(saved{m.current, m.results})
	if err != nil {
		return err
	}
	// The record has to survive a sudden power-off, so it goes straight to the disk, not to the system's memory.
	temporary := m.path + ".new"
	target, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = target.Write(content)
	if err = errors.Join(err, target.Sync(), target.Close()); err != nil {
		return err
	}
	return os.Rename(temporary, m.path)
}
