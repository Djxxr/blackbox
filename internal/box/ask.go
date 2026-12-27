package box

import (
	"cmp"
	"slices"
	"time"

	"blackbox/internal/events"
	"blackbox/internal/inventory"
	"blackbox/internal/record"
	"blackbox/internal/slow"
)

// Bucket is a piece of the timeline. Shares are per mille, network in KB/s, and -1 means no sample.
type Bucket struct {
	CPU    int `json:"cpu"`
	CPUTop int `json:"cpuTop"`
	Mem    int `json:"mem"`
	Disk   int `json:"disk"`
	GPU    int `json:"gpu"`
	Net    int `json:"net"`
}

type Mark struct {
	Time   int64       `json:"time"`
	Kind   events.Kind `json:"kind"`
	Type   events.Type `json:"type,omitempty"`
	Title  string      `json:"title"`
	Detail string      `json:"detail,omitempty"`
}

const Changed events.Kind = "change"

type Tape struct {
	From     int64          `json:"from"`
	To       int64          `json:"to"`
	Buckets  []*Bucket      `json:"buckets"` // null where nothing was recording
	Episodes []slow.Episode `json:"episodes"`
	Marks    []Mark         `json:"marks"`
	Since    int64          `json:"since"`
}

func (b *Box) Tape(from, to int64, count int) (Tape, error) {
	tape := Tape{From: from, To: to, Buckets: make([]*Bucket, count), Since: b.samples.First()}
	type sums struct{ n, cpu, mem, disk, gpu, gpus, net int }
	totals := make([]sums, count)
	finder := slow.Finder{Limits: slow.For(b.settings.Get().Slow)}
	err := b.samples.Read(from, to, func(sample record.Sample) bool {
		finder.Add(sample)
		i := min(int((sample.Time-from)*int64(count)/max(to-from, 1)), count-1)
		sum := &totals[i]
		if tape.Buckets[i] == nil {
			tape.Buckets[i] = &Bucket{}
		}
		tape.Buckets[i].CPUTop = max(tape.Buckets[i].CPUTop, int(sample.CPU))
		sum.n++
		sum.cpu += int(sample.CPU)
		sum.mem += int(sample.Mem)
		sum.disk += int(sample.Disk)
		sum.net += int(sample.NetIn) + int(sample.NetOut)
		if sample.GPU != record.NoGPU {
			sum.gpu += int(sample.GPU)
			sum.gpus++
		}
		return true
	})
	for i, bucket := range tape.Buckets {
		if sum := totals[i]; bucket != nil {
			bucket.CPU, bucket.Mem, bucket.Disk, bucket.Net = sum.cpu/sum.n, sum.mem/sum.n, sum.disk/sum.n, sum.net/sum.n
			bucket.GPU = -1
			if sum.gpus > 0 {
				bucket.GPU = sum.gpu / sum.gpus
			}
		}
	}
	tape.Episodes = finder.Episodes()
	tape.Marks = b.Marks(from, to)
	return tape, err
}

// Marks returns everything that happened: entries from the system log and changes found by Blackbox.
func (b *Box) Marks(from, to int64) []Mark {
	b.mutex.Lock()
	known, times := b.events, slices.Clone(b.times)
	b.mutex.Unlock()
	marks := []Mark{}
	for _, event := range known {
		if at := event.Time.UnixMilli(); at >= from && at <= to {
			marks = append(marks, Mark{at, event.Kind, event.Type, event.Title, event.Detail})
		}
	}
	for i := 1; i < len(times); i++ {
		if at := times[i].UnixMilli(); at >= from && at <= to {
			marks = append(marks, b.changesAt(times[i-1], times[i])...)
		}
	}
	slices.SortStableFunc(marks, func(a, b Mark) int { return cmp.Compare(a.Time, b.Time) })
	return marks
}

// changesAt compares two neighbouring snapshots. The past doesn't change, so the result is remembered.
func (b *Box) changesAt(previous, at time.Time) []Mark {
	key := [2]int64{previous.Unix(), at.Unix()}
	if known, found := b.compared.Load(key); found {
		return known.([]Mark)
	}
	before, errBefore := b.load(previous)
	after, errAfter := b.load(at)
	if errBefore != nil || errAfter != nil {
		return nil
	}
	var marks []Mark
	for _, change := range inventory.Diff(before, after) {
		// Installations are already in the log with the exact time, and ports change every time a program starts.
		if change.Category != inventory.Programs && change.Category != inventory.Ports {
			marks = append(marks, Mark{at.UnixMilli(), Changed, "", describe(change), cmp.Or(change.After, change.Before)})
		}
	}
	b.compared.Store(key, marks)
	return marks
}

func describe(change inventory.Change) string {
	title := ""
	for _, category := range inventory.Categories {
		if category.ID == change.Category {
			title = category.Title
		}
	}
	verb := map[string]string{"added": "new entry", "removed": "entry disappeared", "changed": "change"}[change.Kind]
	return title + ", " + verb + ": " + change.Name
}

type Moment struct {
	From    int64         `json:"from"`
	To      int64         `json:"to"`
	Samples int           `json:"samples"`
	CPU     int           `json:"cpu"`
	Mem     int           `json:"mem"`
	Disk    int           `json:"disk"`
	GPU     int           `json:"gpu"`
	GPUTemp int           `json:"gpuTemp"`
	NetIn   int           `json:"netIn"`
	NetOut  int           `json:"netOut"`
	Front   string        `json:"front"`
	Procs   []record.Proc `json:"procs"`
}

// Moment averages everything that happened between two points in time.
func (b *Box) Moment(from, to int64) (Moment, error) {
	moment := Moment{From: from, To: to, GPU: -1, Procs: []record.Proc{}}
	type usage struct{ cpu, mem, disk uint64 }
	used, fronts := map[string]usage{}, map[string]int{}
	gpu, gpus := 0, 0
	err := b.samples.Read(from, to, func(sample record.Sample) bool {
		moment.Samples++
		moment.CPU += int(sample.CPU)
		moment.Mem += int(sample.Mem)
		moment.Disk += int(sample.Disk)
		moment.NetIn += int(sample.NetIn)
		moment.NetOut += int(sample.NetOut)
		moment.GPUTemp = max(moment.GPUTemp, int(sample.GPUTemp))
		if sample.GPU != record.NoGPU {
			gpu += int(sample.GPU)
			gpus++
		}
		fronts[sample.Front]++
		for _, proc := range sample.Procs {
			sum := used[proc.Name]
			used[proc.Name] = usage{sum.cpu + uint64(proc.CPU), sum.mem + uint64(proc.Mem), sum.disk + uint64(proc.Disk)}
		}
		return true
	})
	if moment.Samples == 0 {
		return moment, err
	}
	n := moment.Samples
	for _, value := range []*int{&moment.CPU, &moment.Mem, &moment.Disk, &moment.NetIn, &moment.NetOut} {
		*value /= n
	}
	if gpus > 0 {
		moment.GPU = gpu / gpus
	}
	for name, count := range fronts {
		if count > fronts[moment.Front] || count == fronts[moment.Front] && name < moment.Front {
			moment.Front = name
		}
	}
	for name, sum := range used {
		moment.Procs = append(moment.Procs, record.Proc{
			Name: name, CPU: uint16(sum.cpu / uint64(n)), Mem: uint32(sum.mem / uint64(n)), Disk: uint32(sum.disk / uint64(n)),
		})
	}
	slices.SortFunc(moment.Procs, func(a, b record.Proc) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(b.Mem, a.Mem), cmp.Compare(a.Name, b.Name))
	})
	return moment, err
}

type Comparison struct {
	From    time.Time          `json:"from"` // times of the snapshots that were really compared
	To      time.Time          `json:"to"`
	First   time.Time          `json:"first"` // the oldest snapshot, only events are known before it
	Changes []inventory.Change `json:"changes"`
	Marks   []Mark             `json:"marks"`
}

func (b *Box) Compare(from, to time.Time) (Comparison, error) {
	times := b.Times()
	result := Comparison{Changes: []inventory.Change{}, Marks: []Mark{}}
	for _, mark := range b.Marks(from.UnixMilli(), to.UnixMilli()) {
		if mark.Kind != Changed {
			result.Marks = append(result.Marks, mark)
		}
	}
	if len(times) == 0 {
		return result, nil
	}
	result.First, result.From, result.To = times[0], pick(times, from), pick(times, to)
	before, err := b.load(result.From)
	if err != nil {
		return result, err
	}
	after, err := b.load(result.To)
	if err != nil {
		return result, err
	}
	result.Changes = inventory.Diff(before, after)
	return result, nil
}

// pick chooses the snapshot valid at a given moment, and the oldest one before the history begins.
func pick(times []time.Time, at time.Time) time.Time {
	chosen := times[0]
	for _, candidate := range times {
		if !candidate.After(at) {
			chosen = candidate
		}
	}
	return chosen
}

func (b *Box) Times() []time.Time {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return slices.Clone(b.times)
}

func (b *Box) Inventory() inventory.Snapshot {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.latest
}

// Usage is the average use of one program over a longer time.
type Usage struct {
	Name string `json:"name"`
	CPU  int    `json:"cpu"`  // per mille of the whole processor
	Mem  int    `json:"mem"`  // MB
	Disk int    `json:"disk"` // KB/s
	Time int    `json:"time"` // percent of samples in which the program stood out
	Used bool   `json:"used"` // whether it was in the foreground at least once in that time
}

const (
	mostUsage   = 200
	usedEnough  = 5 // this many samples in the foreground are deliberate use, not a window flashing by
	fewestTotal = 30
)

// Load counts what kept the computer busy on average, not at one moment.
func (b *Box) Load(from, to int64) ([]Usage, error) {
	type sum struct{ cpu, mem, disk, seen, front int }
	sums, total := map[string]*sum{}, 0
	of := func(name string) *sum {
		if sums[name] == nil {
			sums[name] = &sum{}
		}
		return sums[name]
	}
	err := b.samples.Read(from, to, func(sample record.Sample) bool {
		total++
		if sample.Front != "" {
			of(sample.Front).front++
		}
		for _, proc := range sample.Procs {
			used := of(proc.Name)
			used.cpu += int(proc.CPU)
			used.mem += int(proc.Mem)
			used.disk += int(proc.Disk)
			used.seen++
		}
		return true
	})
	usage := []Usage{}
	if total < fewestTotal {
		return usage, err
	}
	for name, used := range sums {
		if used.seen > 0 {
			// Memory is averaged over the samples in which the program was visible, otherwise it would come out too small.
			usage = append(usage, Usage{name, used.cpu / total, used.mem / used.seen, used.disk / total, 100 * used.seen / total, used.front >= usedEnough})
		}
	}
	slices.SortFunc(usage, func(a, b Usage) int {
		return cmp.Or(cmp.Compare(b.Mem*b.Time, a.Mem*a.Time), cmp.Compare(b.CPU, a.CPU), cmp.Compare(a.Name, b.Name))
	})
	return usage[:min(len(usage), mostUsage)], err
}

// Now returns the last sample and how much Blackbox itself uses.
func (b *Box) Now() (sample record.Sample, selfCPU float64, selfMem uint64) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.last, b.selfCPU, b.selfMem
}
