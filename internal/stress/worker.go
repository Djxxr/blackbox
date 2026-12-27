package stress

import (
	"encoding/json"
	"fmt"
	"io"
	"math/bits"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Command is the command with which Blackbox starts itself to load the computer.
const Command = "stress"

// Kinds of work of the separate process.
const (
	workAll    = "all"   // all cores at once
	workEach   = "each"  // cores one by one, because a single one clocks the highest
	workMemory = "ram"   // all free RAM
	workMixed  = "mixed" // CPU i RAM naraz
	workAwake  = "awake" // only makes sure that the computer doesn't fall asleep during the GPU test
)

const (
	tellEvery  = time.Second
	stepWords  = 1 << 17 // 1 MB, the longest piece of work between asking whether it is over
	mostFaults = 50
)

// report is one line from the process with the load.
type report struct {
	Checks int64  `json:"checks,omitempty"` // how many comparisons matched
	MB     int64  `json:"mb,omitempty"`     // how much RAM was checked in total
	Core   int    `json:"core"`             // which core is being worked on, -1 when all of them
	Fault  string `json:"fault,omitempty"`
}

type worker struct {
	stop   atomic.Bool
	checks atomic.Int64
	words  atomic.Int64
	core   atomic.Int64
	faults atomic.Int64
	mutex  sync.Mutex
	output *json.Encoder
}

// Work runs in a separate process until the parent closes the input or disappears itself.
func Work(arguments []string, input io.Reader, output io.Writer) error {
	if len(arguments) != 3 {
		return fmt.Errorf("Blackbox runs this command by itself")
	}
	megabytes, err := strconv.Atoi(arguments[1])
	if err != nil {
		return err
	}
	seconds, err := strconv.Atoi(arguments[2])
	if err != nil {
		return err
	}
	politely()
	w := &worker{output: json.NewEncoder(output)}
	w.core.Store(-1)
	go func() {
		io.Copy(io.Discard, input)
		w.stop.Store(true)
		time.Sleep(3 * time.Second)
		os.Exit(0) // the work didn't finish in time
	}()
	expected, scratch := make([]uint64, len(kernels)), make([]byte, hashSize)
	for i, kernel := range kernels {
		expected[i] = kernel.run(scratch)
	}
	var group sync.WaitGroup
	each := func(work func(core int)) {
		for core := range runtime.NumCPU() {
			group.Add(1)
			go func() { defer group.Done(); work(core) }()
		}
	}
	share := megabytes * (1 << 17) / runtime.NumCPU()
	switch arguments[0] {
	case workAll:
		each(func(core int) { w.compute(core, expected, func() bool { return true }) })
	case workEach:
		group.Add(1)
		go func() { defer group.Done(); w.inTurn(time.Duration(seconds)*time.Second, expected) }()
	case workMemory:
		each(func(core int) { w.remember(core, share) })
	case workMixed:
		each(func(core int) {
			if core%2 == 0 {
				w.compute(core, expected, func() bool { return true })
			} else {
				w.remember(core, 2*share)
			}
		})
	case workAwake:
	default:
		return fmt.Errorf("unknown kind of work")
	}
	for !w.stop.Load() {
		w.tell(report{Checks: w.checks.Load(), MB: w.words.Load() >> 17, Core: int(w.core.Load())})
		time.Sleep(tellEvery)
	}
	group.Wait()
	return nil
}

func (w *worker) tell(line report) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if w.output.Encode(line) != nil { // the parent is gone
		w.stop.Store(true)
	}
}

func (w *worker) fault(core int, text string) {
	if w.faults.Add(1) <= mostFaults {
		w.tell(report{Core: core, Fault: text})
	}
}

// compute calculates the same thing over and over on one core and compares the results.
func (w *worker) compute(core int, expected []uint64, goOn func() bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pin(core)
	scratch := make([]byte, hashSize)
	for i := core; !w.stop.Load() && goOn(); i++ {
		kernel := i % len(kernels)
		if got := kernels[kernel].run(scratch); got != expected[kernel] {
			w.fault(core, fmt.Sprintf("wrong result of calculations (%s), %d bits differ", kernels[kernel].name, bits.OnesCount64(got^expected[kernel])))
		}
		w.checks.Add(1)
	}
}

func (w *worker) inTurn(each time.Duration, expected []uint64) {
	for core := 0; !w.stop.Load(); core = (core + 1) % runtime.NumCPU() {
		w.core.Store(int64(core))
		until := time.Now().Add(each)
		w.compute(core, expected, func() bool { return time.Now().Before(until) })
	}
}

// remember fills RAM with a pattern, reads it, flips every bit and reads it once more.
func (w *worker) remember(core, words int) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pin(core)
	block := make([]uint64, words)
	for round := uint64(core + 1); ; round++ {
		seed := round * 0xd1342543de82ef95
		for _, pass := range []func([]uint64, int, uint64) int{fill, turn, last} {
			for step := 0; step < len(block); step += stepWords {
				if w.stop.Load() {
					return
				}
				part := block[step:min(step+stepWords, len(block))]
				if bad := pass(part, step, seed); bad > 0 {
					w.fault(core, fmt.Sprintf("RAM gave back something other than it received in %d places", bad))
				}
				w.words.Add(int64(len(part)))
			}
		}
	}
}

// Every place gets a different number, so it also comes to light when RAM mixes up an address.
const spread = 0x9e3779b97f4a7c15

func fill(part []uint64, from int, seed uint64) int {
	for i := range part {
		part[i] = uint64(from+i)*spread ^ seed
	}
	return 0
}

func turn(part []uint64, from int, seed uint64) (bad int) {
	for i, had := range part {
		if had != uint64(from+i)*spread^seed {
			bad++
		}
		part[i] = ^(uint64(from+i)*spread ^ seed)
	}
	return bad
}

func last(part []uint64, from int, seed uint64) (bad int) {
	for i, had := range part {
		if had != ^(uint64(from+i)*spread ^ seed) {
			bad++
		}
	}
	return bad
}
