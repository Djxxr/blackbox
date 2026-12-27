package stress

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"blackbox/internal/sensors"
)

// The same test file also plays the separate process with the load.
func TestMain(m *testing.M) {
	switch os.Getenv("BLACKBOX_WORK") {
	case "real":
		if Work(os.Args[1:], os.Stdin, os.Stdout) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	case "liar":
		json.NewEncoder(os.Stdout).Encode(report{Core: 3, Fault: "wrong result of calculations (AVX and FMA), 1 bits differ"})
		time.Sleep(time.Minute)
	case "dies":
		os.Exit(3)
	case "hungry":
		os.Stderr.WriteString("fatal error: runtime: out of memory")
		os.Exit(2)
	}
	os.Exit(m.Run())
}

type bench struct {
	worker   string
	readings []sensors.Reading
	hardware int
	booted   time.Time
	finished chan Result
}

func (b *bench) system() System {
	return System{
		Launch: func(work string, megabytes, seconds int) *exec.Cmd {
			command := exec.Command(os.Args[0], work, strconv.Itoa(megabytes), strconv.Itoa(seconds))
			command.Env = append(os.Environ(), "BLACKBOX_WORK="+b.worker)
			return command
		},
		Memory:   func() (int, int) { return 4096, 2048 },
		Booted:   func() time.Time { return b.booted },
		Sensors:  func() ([]sensors.Reading, time.Time) { return b.readings, time.Now() },
		Hurry:    func(bool) {},
		Hardware: func(time.Time, time.Time) (int, int) { return b.hardware, 0 },
		Finished: func(result Result, _ bool) { b.finished <- result },
	}
}

func newBench(worker string) *bench { return &bench{worker: worker, finished: make(chan Result, 1)} }

func begin(t *testing.T, b *bench, parts ...Part) *Manager {
	manager, err := Open(t.TempDir(), b.system())
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(parts, 10); err != nil {
		t.Fatal(err)
	}
	// A real test takes minutes, and here seconds are enough.
	manager.mutex.Lock()
	for i := range manager.current.Phases {
		manager.current.Phases[i].Length = 3 * time.Second
	}
	manager.mutex.Unlock()
	return manager
}

func wait(t *testing.T, b *bench) Result {
	select {
	case result := <-b.finished:
		return result
	case <-time.After(60 * time.Second):
		t.Fatal("test się nie skończył")
		return Result{}
	}
}

func TestRealWorkPassesOnHealthyComputer(t *testing.T) {
	b := newBench("real")
	manager := begin(t, b, CPU, RAM)
	result := wait(t, b)
	if result.Outcome != Passed || result.Checks == 0 || result.Checked == 0 || result.Memory == 0 || len(result.Faults) > 0 {
		t.Errorf("%+v", result)
	}
	if verdict := result.Verdict(); verdict.Unknown == "" || !strings.Contains(verdict.Title, "without errors") {
		t.Errorf("%+v", verdict)
	}
	if status := manager.Status(); status.Current != nil || len(status.Results) != 1 {
		t.Errorf("%+v", status)
	}
}

func TestWrongResultIsReported(t *testing.T) {
	b := newBench("liar")
	begin(t, b, CPU)
	result := wait(t, b)
	if result.Outcome != Failed || len(result.Faults) == 0 || result.Faults[0].Core != 3 || result.Phases[0].Outcome != "bad" {
		t.Errorf("%+v", result)
	}
	if verdict := result.Verdict(); !strings.Contains(verdict.Causes[0].Text, "CPU") || len(verdict.Steps) == 0 {
		t.Errorf("%+v", verdict)
	}
}

func TestSuddenEndIsAFaultButMissingMemoryIsNot(t *testing.T) {
	b := newBench("dies")
	begin(t, b, CPU)
	if result := wait(t, b); result.Outcome != Failed {
		t.Errorf("%+v", result)
	}
	b = newBench("hungry")
	manager := begin(t, b, RAM)
	<-manager.done
	if result := manager.Status().Results[0]; result.Outcome != Empty || len(result.Notes) == 0 || len(result.Faults) > 0 {
		t.Errorf("%+v", result)
	}
}

func TestHeatStopsTheTest(t *testing.T) {
	b := newBench("real")
	b.readings = []sensors.Reading{{Kind: sensors.Temperature, Part: sensors.CPU, Device: "CPU", Name: "Package", Value: 101}}
	manager, _ := Open(t.TempDir(), b.system())
	if err := manager.Start([]Part{CPU}, 120); err != nil {
		t.Fatal(err)
	}
	if result := wait(t, b); result.Outcome != Hot || result.MaxCPU != 101 {
		t.Errorf("%+v", result)
	}
}

func TestStopIsQuickAndNotAFailure(t *testing.T) {
	b := newBench("real")
	manager, _ := Open(t.TempDir(), b.system())
	if err := manager.Start([]Part{RAM}, 120); err != nil {
		t.Fatal(err)
	}
	if manager.Start([]Part{CPU}, 10) == nil {
		t.Error("dwa testy naraz")
	}
	time.Sleep(2 * time.Second)
	started := time.Now()
	manager.Stop()
	if took := time.Since(started); took > 4*time.Second {
		t.Errorf("przerwanie trwało %v", took)
	}
	if results := manager.Status().Results; len(results) != 1 || results[0].Outcome != Stopped {
		t.Errorf("%+v", results)
	}
	manager.Stop() // the second time breaks nothing
}

func TestCrashIsRecognizedAfterRestart(t *testing.T) {
	pulse := time.Now().Add(-10 * time.Minute)
	phases, _ := Plan([]Part{CPU, RAM}, 10)
	left := Result{Started: pulse.Add(-5 * time.Minute), Pulse: pulse, PhaseAt: pulse.Add(-80 * time.Second), Phases: phases, Phase: 2}
	for name, test := range map[string]struct {
		booted  time.Time
		already Outcome
		want    Outcome
	}{
		"the computer went down":    {pulse.Add(time.Minute), "", Crashed},
		"zamknięto tylko Blackboxa": {pulse.Add(-time.Hour), "", Interrupted},
		"test już się skończył":     {pulse.Add(time.Minute), Passed, Passed},
	} {
		directory := t.TempDir()
		left.Outcome = test.already
		content, _ := json.Marshal(saved{Current: &left})
		os.WriteFile(filepath.Join(directory, file), content, 0o600)
		b := newBench("")
		b.booted = test.booted
		manager, err := Open(directory, b.system())
		if err != nil {
			t.Fatal(err)
		}
		result := manager.Status().Results[0]
		if result.Outcome != test.want {
			t.Errorf("%s: %s", name, result.Outcome)
		}
		if verdict := result.Verdict(); test.want == Crashed && (!strings.Contains(verdict.Title, "RAM") || !strings.Contains(verdict.Text, "1 min 20 s")) {
			t.Errorf("%+v", verdict)
		}
		if again, _ := Open(directory, b.system()); again.Status().Current != nil || len(again.Status().Results) != 1 {
			t.Error("ten sam wynik nie może pojawić się dwa times")
		}
	}
}

func TestClosedWindowMeansGPUWasNotTested(t *testing.T) {
	b := newBench("real")
	manager := begin(t, b, GPU)
	manager.Report(Screen{Card: "SwiftShader", Software: true})
	<-manager.done
	result := manager.Status().Results[0]
	if result.Outcome == Passed || len(result.Notes) == 0 {
		t.Errorf("niesprawdzone GPU nie może wyjść jako sprawne: %+v", result)
	}
}

func TestLostCardIsAFault(t *testing.T) {
	b := newBench("real")
	manager := begin(t, b, GPU)
	time.Sleep(200 * time.Millisecond)
	manager.Report(Screen{Card: "GTX", Frames: 10})
	manager.Report(Screen{Card: "GTX", Frames: 20, Wrong: 2, Lost: true})
	if result := wait(t, b); result.Outcome != Failed || len(result.Faults) != 2 || result.Frames != 20 {
		t.Errorf("%+v", result)
	}
}

func TestPlanFillsTheTime(t *testing.T) {
	for _, minutes := range Lengths {
		phases, err := Plan(Parts, minutes)
		total := time.Duration(0)
		for _, phase := range phases {
			total += phase.Length
		}
		if err != nil || (total-time.Duration(minutes)*time.Minute).Abs() > 5*time.Second || len(phases) != 5 {
			t.Errorf("%v %v %+v", err, total, phases)
		}
	}
	if _, err := Plan(nil, 10); err == nil {
		t.Error("pusty test")
	}
	if _, err := Plan([]Part{"disk"}, 10); err == nil {
		t.Error("unknown part")
	}
}

func TestMemoryCheckSeesOneChangedBit(t *testing.T) {
	part := make([]uint64, 1000)
	fill(part, 5000, 77)
	part[400] ^= 1 << 13
	if turn(part, 5000, 77) != 1 {
		t.Error("błąd przepadł")
	}
	part[7] ^= 1
	if last(part, 5000, 77) != 1 {
		t.Error("błąd przepadł przy odwróconych bitach")
	}
}

func TestSystemFacts(t *testing.T) {
	total, free := Memory()
	if total <= 0 || free <= 0 || free > total {
		t.Error(total, free)
	}
	if booted := Booted(); booted.IsZero() || booted.After(time.Now()) {
		t.Error(booted)
	}
	t.Log(runtime.NumCPU(), total, free, Booted())
}
