package disks

import (
	"context"
	"crypto/rand"
	"errors"
	random "math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"
)

// Speed mierzy prędkość dysku na własnym pliku, z pominięciem pamięci podręcznej systemu.
type Speed struct {
	mutex  sync.Mutex
	state  Test
	cancel context.CancelFunc
}

type Test struct {
	Running bool      `json:"running"`
	Volume  string    `json:"volume"`
	Phase   string    `json:"phase"`
	Percent int       `json:"percent"`
	At      time.Time `json:"at"`
	Results []Result  `json:"results"`
	Failure string    `json:"failure"`
}

type Result struct {
	Name    string  `json:"name"`
	MB      float64 `json:"mb"`      // MB/s
	Per     float64 `json:"per"`     // operacji na sekundę, tylko przy małych blokach
	Latency float64 `json:"latency"` // mikrosekundy
}

const (
	fileSize  = 1 << 30
	bigBlock  = 1 << 20
	tinyBlock = 4 << 10
	phaseTime = 5 * time.Second
	spareRoom = 5 << 30 // tyle ma zostać wolne po założeniu pliku
	queue     = 8       // tyle dużych bloków naraz, jak przy kopiowaniu
	testName  = "blackbox-speed.tmp"
)

func (s *Speed) State() Test {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	state := s.state
	state.Results = append([]Result{}, state.Results...)
	return state
}

// Start mierzy dysk, na którym leży podany katalog. Katalog musi już istnieć i dać się zapisywać.
func (s *Speed) Start(volume, directory string) error {
	free, err := freeSpace(directory)
	if err != nil {
		return err
	}
	if free < fileSize+spareRoom {
		return errors.New("not enough space. The measurement needs 1 GB and leaves at least 5 GB free")
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.state.Running {
		return errors.New("a measurement is already running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.state = Test{Running: true, Volume: volume, At: time.Now()}
	go func() {
		err := s.run(ctx, filepath.Join(directory, testName), fileSize, phaseTime)
		stopped := ctx.Err() != nil
		cancel()
		s.set(func(state *Test) {
			state.Running, state.Phase, state.Percent = false, "", 0
			if stopped {
				state.Failure = "Measurement stopped."
			} else if err != nil {
				state.Failure = err.Error()
			}
		})
	}()
	return nil
}

func (s *Speed) Stop() {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *Speed) set(change func(*Test)) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	change(&s.state)
}

// aligned zwraca pamięć ułożoną tak, jak wymaga zapis z pominięciem pamięci podręcznej.
func aligned(size int) []byte {
	raw := make([]byte, size+4096)
	shift := (4096 - int(uintptr(unsafe.Pointer(&raw[0]))&4095)) & 4095
	return raw[shift : shift+size]
}

func (s *Speed) run(ctx context.Context, path string, size int64, length time.Duration) error {
	os.Remove(path)
	defer os.Remove(path)
	file, err := openDirect(path)
	if err != nil {
		return err
	}
	defer file.Close()
	block := aligned(bigBlock)
	rand.Read(block) // zera niektóre dyski tylko udają, że zapisują
	s.set(func(state *Test) { state.Phase = "Preparing the file" })
	for at := int64(0); at < size; at += bigBlock {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := file.WriteAt(block, at); err != nil {
			return err
		}
		s.set(func(state *Test) { state.Percent = int(20 * at / size) })
	}
	if err := file.Sync(); err != nil {
		return err
	}

	phases := []struct {
		name    string
		block   int
		workers int
		write   bool
		order   bool
	}{
		{"Sequential read", bigBlock, queue, false, true},
		{"Sequential write", bigBlock, queue, true, true},
		{"Small file read", tinyBlock, 1, false, false},
		{"Small file write", tinyBlock, 1, true, false},
	}
	for i, phase := range phases {
		s.set(func(state *Test) { state.Phase, state.Percent = phase.name, 20+20*i })
		var next, done, waited int64
		var mutex sync.Mutex
		var failure error
		began := time.Now()
		var workers sync.WaitGroup
		for range phase.workers {
			workers.Add(1)
			go func() {
				defer workers.Done()
				buffer := aligned(phase.block)
				copy(buffer, block)
				for time.Since(began) < length && ctx.Err() == nil {
					at := random.Int64N(size/int64(phase.block)) * int64(phase.block)
					if phase.order {
						mutex.Lock()
						at = next % size
						next += int64(phase.block)
						mutex.Unlock()
					}
					start := time.Now()
					var err error
					if phase.write {
						_, err = file.WriteAt(buffer, at)
					} else {
						_, err = file.ReadAt(buffer, at)
					}
					mutex.Lock()
					done++
					waited += int64(time.Since(start))
					failure = errors.Join(failure, err)
					mutex.Unlock()
					if err != nil {
						return
					}
				}
			}()
		}
		workers.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if failure != nil {
			return failure
		}
		seconds := time.Since(began).Seconds()
		result := Result{Name: phase.name, MB: float64(done) * float64(phase.block) / 1e6 / seconds}
		if phase.block == tinyBlock {
			result.Per, result.Latency = float64(done)/seconds, float64(waited)/float64(max(1, done))/1e3
		}
		s.set(func(state *Test) { state.Results = append(state.Results, result) })
	}
	return nil
}
