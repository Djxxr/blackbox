// Package box to rejestrator: nagrywa w tle i odpowiada na pytania o przeszłość.
package box

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"blackbox/internal/boost"
	"blackbox/internal/cooling"
	"blackbox/internal/deep"
	"blackbox/internal/diagnose"
	"blackbox/internal/disks"
	"blackbox/internal/events"
	"blackbox/internal/inventory"
	"blackbox/internal/meter"
	"blackbox/internal/network"
	"blackbox/internal/record"
	"blackbox/internal/sensors"
	"blackbox/internal/settings"
	"blackbox/internal/stress"
)

const (
	inventoryEvery = 15 * time.Minute
	eventsEvery    = 10 * time.Minute
	eventsOverlap  = time.Hour // dziennik systemu potrafi dopisać coś z opóźnieniem

	eventsBack  = 30 * 24 * time.Hour // tak daleko sięga pierwsze czytanie dziennika systemu
	keepHistory = 120 * 24 * time.Hour

	snapshotLayout = "20060102T150405Z"
	snapshotSuffix = ".json.gz"
	eventsFile     = "events.json"
	deepFile       = "deep.json"
)

type Box struct {
	Notify func(Alert)  // ustawiane przed nagrywaniem, może być puste
	Boost  *boost.Boost // tak samo
	Stress *stress.Manager
	// Cooling mówi usłudze wentylatorów, w co się gra. Też może być puste.
	Cooling *cooling.Follower

	directory string
	samples   *record.Log
	settings  *settings.Store
	wake      chan struct{}

	mutex     sync.Mutex
	times     []time.Time // chwile zapisanych spisów, od najstarszego
	latest    inventory.Snapshot
	events    []events.Event
	selfCPU   float64
	selfMem   uint64
	last      record.Sample
	inventing sync.Mutex
	careMutex sync.Mutex
	reading   sync.Mutex   // dziennik systemu czyta naraz tylko jeden wątek
	deep      *deep.Report // wynik ostatniego Deep scan
	readOnce  bool         // czy dziennik systemu był już czytany od uruchomienia
	blind     bool         // dziennika systemu nie da się przeczytać
	compared  sync.Map     // zmiany między sąsiednimi spisami
	slowDays  sync.Map     // obciążenie z dni, które już minęły

	sensors      []sensors.Reading
	sensorSource sensors.Source
	sensedAt     time.Time

	hurry    atomic.Bool  // trwa test stabilności
	nets     []record.Net // ostatnia minuta prób połączenia
	route    network.Route
	netWake  chan struct{}
	programs *meter.Watch

	played Played
	Disks  *disks.Book // historia dysków

	coolMutex   sync.Mutex
	coolSamples []cooling.Sample
	coolRead    time.Time

	usualMutex sync.Mutex
	usually    diagnose.Usual
	usualAt    time.Time
}

func Open(directory string, choices *settings.Store) (*Box, error) {
	samples, err := record.Open(filepath.Join(directory, "samples"))
	if err != nil {
		return nil, err
	}
	box := &Box{directory: directory, samples: samples, settings: choices, wake: make(chan struct{}, 1), netWake: make(chan struct{}, 1), Disks: disks.Open(directory)}
	if err := os.MkdirAll(box.snapshots(), 0o700); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(box.snapshots())
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if at, err := time.Parse(snapshotLayout+snapshotSuffix, entry.Name()); err == nil {
			box.times = append(box.times, at)
		}
	}
	slices.SortFunc(box.times, time.Time.Compare)
	for len(box.times) > 0 {
		newest := box.times[len(box.times)-1]
		if box.latest, err = box.load(newest); err == nil {
			break
		}
		// Uszkodzony spis nie może zablokować startu ani udawać, że wszystko zniknęło.
		log.Printf("Skipping a damaged snapshot from %s: %v", newest, err)
		box.times = box.times[:len(box.times)-1]
	}
	content, err := os.ReadFile(filepath.Join(directory, eventsFile))
	if err == nil {
		err = json.Unmarshal(content, &box.events)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("Reading events from scratch: %v", err)
	}
	if content, err := os.ReadFile(filepath.Join(directory, deepFile)); err == nil {
		var report deep.Report
		if err := json.Unmarshal(content, &report); err == nil {
			box.deep = &report
		}
	}
	return box, nil
}

// Deep zwraca wynik ostatniego Deep scan albo nil.
func (b *Box) Deep() *deep.Report {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.deep
}

func (b *Box) KeepDeep(report deep.Report) error {
	if before := b.Deep(); before != nil {
		report.Keep(*before)
	}
	content, err := json.Marshal(report)
	if err == nil {
		err = replace(filepath.Join(b.directory, deepFile), content)
	}
	b.mutex.Lock()
	b.deep = &report
	b.mutex.Unlock()
	b.noteDisks(deepHealth(report))
	return err
}

// Record nagrywa, aż `stop` zostanie zamknięty.
func (b *Box) Record(stop <-chan struct{}) {
	var workers sync.WaitGroup
	workers.Add(6)
	go func() { defer workers.Done(); repeat(stop, disksEvery, b.watchDisks) }()
	go func() { defer workers.Done(); b.connect(stop) }()
	go func() { defer workers.Done(); b.measure(stop) }()
	go func() { defer workers.Done(); b.sense(stop) }()
	go func() {
		defer workers.Done()
		repeat(stop, inventoryEvery, func() {
			if b.settings.Get().Inventory {
				if err := b.TakeInventory(); err != nil {
					log.Printf("Snapshot: %v", err)
				}
			}
			b.forget()
		})
	}()
	go func() { defer workers.Done(); repeat(stop, eventsEvery, b.readEvents) }()
	workers.Wait()
	b.samples.Close()
}

func (b *Box) measure(stop <-chan struct{}) {
	meter := meter.New()
	due := time.Now()
	failed := ""
	for {
		choices := b.settings.Get()
		sample, ready, err := meter.Measure(due)
		if !choices.Window {
			sample.Front = ""
		}
		if ready {
			err = b.samples.Append(sample)
			b.tick(meter)
		}
		// Ten sam błąd co dwie sekundy zapchałby dziennik, więc trafia tam raz.
		if message := text(err); message != failed {
			failed = message
			log.Printf("Measurement: %v", err)
		}
		b.mutex.Lock()
		b.selfCPU, b.selfMem = meter.Self()
		if ready {
			b.last = sample
		}
		b.mutex.Unlock()

		every := time.Duration(choices.Interval) * time.Second
		due = due.Add(every)
		if now := time.Now(); due.Before(now) {
			due = now.Add(every)
		}
		select {
		case <-stop:
			return
		case <-time.After(time.Until(due)):
		}
	}
}

// TakeInventory robi spis i zapisuje go tylko wtedy, gdy coś się zmieniło.
func (b *Box) TakeInventory() error {
	b.inventing.Lock()
	defer b.inventing.Unlock()
	fresh := inventory.Take()
	b.mutex.Lock()
	previous := b.latest
	b.mutex.Unlock()
	if len(b.Times()) > 0 {
		if len(inventory.Diff(previous, fresh)) == 0 && len(fresh.Failed) >= len(previous.Failed) {
			return nil
		}
		fresh = fill(fresh, previous)
	}
	fresh.Time = fresh.Time.UTC().Truncate(time.Second)
	if err := b.save(fresh); err != nil {
		return err
	}
	b.mutex.Lock()
	b.latest = fresh
	b.times = append(b.times, fresh.Time)
	b.mutex.Unlock()
	return nil
}

// fill przepisuje z poprzedniego spisu kategorie, których tym razem nie udało się odczytać.
func fill(fresh, previous inventory.Snapshot) inventory.Snapshot {
	var failed []inventory.Category
	for _, category := range fresh.Failed {
		if slices.Contains(previous.Failed, category) {
			failed = append(failed, category)
			continue
		}
		for _, item := range previous.Items {
			if item.Category == category {
				fresh.Items = append(fresh.Items, item)
			}
		}
	}
	fresh.Failed = failed
	return fresh
}

func (b *Box) readEvents() {
	if !b.settings.Get().EventLog {
		return
	}
	b.reading.Lock()
	defer b.reading.Unlock()
	from := time.Now().Add(-eventsBack)
	b.mutex.Lock()
	known := b.events
	b.mutex.Unlock()
	// Przy starcie cały miesiąc od nowa: nowa wersja może rozumieć wpisy, które poprzednia pominęła.
	first := !b.readOnce
	if !first && len(known) > 0 {
		from = known[len(known)-1].Time.Add(-eventsOverlap)
	}
	fresh, failure := events.Since(from)
	merged := events.Merge(known, fresh)
	b.mutex.Lock()
	b.blind = failure != nil
	b.readOnce = true
	b.mutex.Unlock()
	limit := time.Now().Add(-keepHistory)
	merged = slices.DeleteFunc(merged, func(event events.Event) bool { return event.Time.Before(limit) })
	if !first && len(merged) == len(known) {
		return
	}
	content, err := json.Marshal(merged)
	if err == nil {
		err = replace(filepath.Join(b.directory, eventsFile), content)
	}
	if err != nil {
		log.Printf("Events: %v", err)
	}
	b.mutex.Lock()
	b.events = merged
	b.mutex.Unlock()
	b.announce(known, merged, time.Now())
}

// forget usuwa stare nagrania. Najnowszy ze starych spisów zostaje, bo opisuje stan na początku historii.
func (b *Box) forget() {
	if err := b.samples.Forget(time.Now().AddDate(0, 0, -b.settings.Get().Keep)); err != nil {
		log.Printf("Cleanup: %v", err)
	}
	limit := time.Now().Add(-keepHistory)
	b.mutex.Lock()
	defer b.mutex.Unlock()
	for len(b.times) > 1 && b.times[1].Before(limit) {
		if err := os.Remove(b.path(b.times[0])); err != nil {
			log.Printf("Cleanup: %v", err)
			return
		}
		b.times = b.times[1:]
	}
}

// Apply wprowadza zmienione ustawienia od razu, bez czekania na kolejny kwadrans.
func (b *Box) Apply(before, after settings.Settings) {
	if after.EventLog && !before.EventLog {
		go b.readEvents()
	}
	if after.Inventory && !before.Inventory {
		go func() {
			if err := b.TakeInventory(); err != nil {
				log.Printf("Snapshot: %v", err)
			}
		}()
	}
	if after.Sensors != before.Sensors || after.Outside != before.Outside {
		b.Wake()
	}
	if after.Network && !before.Network {
		select {
		case b.netWake <- struct{}{}:
		default:
		}
	}
	if after.Slow != before.Slow {
		b.slowDays.Clear()
	}
	if after.Keep < before.Keep {
		b.forget()
	}
}

// Erase usuwa całą historię. Ustawienia zostają, a nagrywanie zaczyna się od nowa.
func (b *Box) Erase() error {
	b.inventing.Lock()
	defer b.inventing.Unlock()
	b.reading.Lock()
	defer b.reading.Unlock()
	err := b.samples.Erase()
	b.mutex.Lock()
	defer b.mutex.Unlock()
	for _, at := range b.times {
		err = errors.Join(err, os.Remove(b.path(at)))
	}
	for _, name := range []string{eventsFile, deepFile, maintenanceFile, traceFile, gamesFile, "scans.json"} {
		if failure := os.Remove(filepath.Join(b.directory, name)); !errors.Is(failure, fs.ErrNotExist) {
			err = errors.Join(err, failure)
		}
	}
	b.times, b.events, b.latest, b.deep, b.readOnce = nil, nil, inventory.Snapshot{}, nil, false
	b.compared.Clear()
	b.slowDays.Clear()
	b.usualMutex.Lock()
	b.usually, b.usualAt = diagnose.Usual{}, time.Time{}
	b.usualMutex.Unlock()
	return err
}

// Size podaje, ile miejsca zajmuje historia.
func (b *Box) Size() int64 {
	var total int64
	for _, name := range []string{"samples", "snapshots"} {
		entries, _ := os.ReadDir(filepath.Join(b.directory, name))
		for _, entry := range entries {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
	}
	return total
}

func (b *Box) snapshots() string { return filepath.Join(b.directory, "snapshots") }

func (b *Box) path(at time.Time) string {
	return filepath.Join(b.snapshots(), at.UTC().Format(snapshotLayout)+snapshotSuffix)
}

func (b *Box) save(snapshot inventory.Snapshot) error {
	var content strings.Builder
	packer := gzip.NewWriter(&content)
	if err := errors.Join(json.NewEncoder(packer).Encode(snapshot), packer.Close()); err != nil {
		return err
	}
	return replace(b.path(snapshot.Time), []byte(content.String()))
}

func (b *Box) load(at time.Time) (inventory.Snapshot, error) {
	var snapshot inventory.Snapshot
	file, err := os.Open(b.path(at))
	if err != nil {
		return snapshot, err
	}
	defer file.Close()
	unpacked, err := gzip.NewReader(file)
	if err != nil {
		return snapshot, err
	}
	err = json.NewDecoder(unpacked).Decode(&snapshot)
	snapshot.Modern()
	return snapshot, err
}

// replace podmienia plik w całości, więc przerwany zapis nie zostawia połowy treści.
func replace(path string, content []byte) error {
	temporary := path + ".new"
	if err := os.WriteFile(temporary, content, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func repeat(stop <-chan struct{}, every time.Duration, action func()) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		action()
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
	}
}

func text(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
