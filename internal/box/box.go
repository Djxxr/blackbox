// Package box is the recorder: it records in the background and answers questions about the past.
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
	"blackbox/internal/boots"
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
	"blackbox/internal/watch"
)

const (
	inventoryEvery = 15 * time.Minute
	eventsEvery    = 10 * time.Minute
	eventsOverlap  = time.Hour // the system log may add something late

	eventsBack  = 30 * 24 * time.Hour // the first reading of the system log reaches this far
	keepHistory = 120 * 24 * time.Hour

	snapshotLayout = "20060102T150405Z"
	snapshotSuffix = ".json.gz"
	eventsFile     = "events.json"
	deepFile       = "deep.json"
)

type Box struct {
	Notify func(Alert)  // set before recording, may be empty
	Boost  *boost.Boost // the same
	Stress *stress.Manager
	// Cooling tells the fan service what is being played. It may be empty too.
	Cooling *cooling.Follower

	directory string
	samples   *record.Log
	settings  *settings.Store
	wake      chan struct{}

	mutex     sync.Mutex
	times     []time.Time // times of saved snapshots, from the oldest
	latest    inventory.Snapshot
	events    []events.Event
	selfCPU   float64
	selfMem   uint64
	last      record.Sample
	inventing sync.Mutex
	careMutex sync.Mutex
	reading   sync.Mutex   // only one thread reads the system log at a time
	deep      *deep.Report // the result of the last Deep scan
	readOnce  bool         // whether the system log has been read since startup
	blind     bool         // the system log can't be read
	compared  sync.Map     // changes between neighbouring snapshots
	slowDays  sync.Map     // load from days that have already passed

	sensors      []sensors.Reading
	sensorSource sensors.Source
	sensedAt     time.Time

	hurry    atomic.Bool  // a stability test is running
	nets     []record.Net // the last minute of connection attempts
	route    network.Route
	netWake  chan struct{}
	programs *meter.Watch

	played Played
	Disks  *disks.Book // disk history

	coolMutex   sync.Mutex
	coolSamples []cooling.Sample
	coolRead    time.Time

	Watch       *watch.Manager // catches freezes, may be empty
	caughtMutex sync.Mutex
	caught      *kept
	bootMutex   sync.Mutex
	boots       []boots.Boot
	bootsNext   time.Time
	backMutex   sync.Mutex
	backChecked time.Time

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
		// A damaged snapshot can't block the start or pretend that everything disappeared.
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

// Deep returns the result of the last Deep scan or nil.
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
	b.addBoots(boots.From(report.Boots)...)
	return err
}

// Record records until `stop` is closed.
func (b *Box) Record(stop <-chan struct{}) {
	var workers sync.WaitGroup
	workers.Add(7)
	go func() {
		defer workers.Done()
		repeat(stop, caughtEvery, func() { b.followCaught(); b.followRollbacks(); b.followBoots() })
	}()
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
		// The same error every two seconds would clog the log, so it goes there once.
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

// TakeInventory takes a snapshot and saves it only when something has changed.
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

// fill copies from the previous snapshot the categories that couldn't be read this time.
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
	// The whole month again at startup: a new version may understand entries the previous one skipped.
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

// forget removes old recordings. The newest of the old snapshots stays, because it describes the state at the start of the history.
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

// Apply puts changed settings into effect right away, without waiting for the next quarter of an hour.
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

// Erase deletes the whole history. Settings stay and recording starts anew.
func (b *Box) Erase() error {
	b.inventing.Lock()
	defer b.inventing.Unlock()
	b.reading.Lock()
	defer b.reading.Unlock()
	err := errors.Join(b.samples.Erase(), b.eraseCaught())
	b.mutex.Lock()
	defer b.mutex.Unlock()
	for _, at := range b.times {
		err = errors.Join(err, os.Remove(b.path(at)))
	}
	for _, name := range []string{eventsFile, deepFile, maintenanceFile, traceFile, gamesFile, rollbackFile, bootsFile, "scans.json"} {
		if failure := os.Remove(filepath.Join(b.directory, name)); !errors.Is(failure, fs.ErrNotExist) {
			err = errors.Join(err, failure)
		}
	}
	b.times, b.events, b.latest, b.deep, b.readOnce = nil, nil, inventory.Snapshot{}, nil, false
	b.eraseBoots()
	b.compared.Clear()
	b.slowDays.Clear()
	b.usualMutex.Lock()
	b.usually, b.usualAt = diagnose.Usual{}, time.Time{}
	b.usualMutex.Unlock()
	return err
}

// Size says how much space the history takes.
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

// replace swaps the whole file, so an interrupted write doesn't leave half the content.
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
