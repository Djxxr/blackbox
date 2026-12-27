package diagnose

import (
	"cmp"
	"fmt"
	"slices"

	"blackbox/internal/record"
	"blackbox/internal/sensors"
)

// Load is averaged samples from the last moments.
type Load struct {
	Samples             int
	CPU, Mem, Disk, GPU int // per mille, and -1 means no sample
	Lag                 int // the longest delay of a sample, ms
	Late                int // how many samples were late
	Front               string
	Procs               []record.Proc
}

// Usual is ordinary use from the last week. Without it we don't know whether something is unusual.
type Usual struct {
	Known          bool
	CPU, Mem, Disk int
	Procs          map[string]record.Proc
}

type State string

const (
	Unmeasured State = "unknown"
	Fine       State = "fine"
	Busy       State = "busy" // something works at full speed, but the computer keeps up
	Slow       State = "slow"
)

// Check is one examined component.
type Check struct {
	Part  Part   `json:"part"`
	Title string `json:"title"`
	Value string `json:"value"`
	Usual string `json:"usual"`
	Level int    `json:"level"` // per mille on the bar, and -1 when a bar makes no sense
	Full  bool   `json:"full"`  // the trouble is here
	Note  string `json:"note"`
}

type Culprit struct {
	Name  string `json:"name"`
	Uses  string `json:"uses"`
	Usual string `json:"usual"`
	Front bool   `json:"front"`
}

// Slowdown answers why the computer is slow at this moment.
type Slowdown struct {
	State    State     `json:"state"`
	Title    string    `json:"title"`
	Meaning  string    `json:"meaning"`
	Checks   []Check   `json:"checks"`
	Culprits []Culprit `json:"culprits"`
	Causes   []Cause   `json:"causes"`
	Steps    []string  `json:"steps"`
	Unknown  string    `json:"unknown"`
}

const (
	fewSamples   = 5
	fullRAM      = 900 // per mille
	fullDisk     = 850
	fullCPU      = 850
	fullGPU      = 950
	tightSpace   = 0.1
	mostCulprits = 4
	unusual      = 3 // this many times more than usual is already unusual
)

// Explain looks for the bottleneck. `free` is the share of free space on the system disk, and `threads` the number of CPU threads.
func (load Load) Explain(usual Usual, readings []sensors.Reading, free float64, threads int) Slowdown {
	result := Slowdown{Checks: []Check{}, Culprits: []Culprit{}, Causes: []Cause{}, Steps: []string{}}
	if load.Samples < fewSamples {
		result.State, result.Title = Unmeasured, "Not enough measurements yet"
		result.Meaning = "This test looks at the last 2 minutes. Come back in a moment."
		return result
	}
	typical := func(value int) string {
		if !usual.Known {
			return ""
		}
		return share(value)
	}
	hottest, sensed := sensors.Hottest(readings, sensors.CPU)
	cpuHot := sensed && hottest.Value >= hottest.Limit()
	cardHot := slices.ContainsFunc(readings, func(r sensors.Reading) bool { return r.Name == sensors.Throttling && r.Value > 0 })
	late := load.Lag >= choking

	cpu := Check{Part: CPU, Title: "CPU", Value: share(load.CPU), Usual: typical(usual.CPU), Level: load.CPU, Full: load.CPU >= fullCPU || cpuHot}
	if sensed {
		cpu.Note = decimal(hottest.Value) + "°C"
	}
	ram := Check{Part: RAM, Title: "RAM", Value: share(load.Mem), Usual: typical(usual.Mem), Level: load.Mem, Full: load.Mem >= fullRAM}
	disk := Check{Part: Disk, Title: "Disk", Value: share(load.Disk), Usual: typical(usual.Disk), Level: load.Disk, Full: load.Disk >= fullDisk, Note: "active time"}
	result.Checks = append(result.Checks, cpu, ram, disk)
	if load.GPU >= 0 {
		card := Check{Part: GPU, Title: "GPU", Value: share(load.GPU), Level: load.GPU, Full: cardHot}
		if hot, known := sensors.Hottest(readings, sensors.GPU); known {
			card.Note = decimal(hot.Value) + "°C"
		}
		result.Checks = append(result.Checks, card)
	}
	reaction := Check{Part: System, Title: "System response", Value: "on time", Level: -1, Full: late}
	if late {
		reaction.Value = decimal(float64(load.Lag)/1000) + " s delay"
	}
	space := Check{Part: Disk, Title: "Disk space", Value: fmt.Sprintf("%.0f%% free", free*100), Level: int((1 - free) * 1000), Full: free < tightSpace}
	result.Checks = append(result.Checks, reaction, space)

	full := ""
	by := func(p record.Proc) uint32 { return uint32(p.CPU) }
	uses := func(p record.Proc) string { return share(int(p.CPU)) + " CPU" }
	switch {
	case ram.Full:
		full = "ram"
		result.State, result.Title = Slow, "RAM is the bottleneck"
		result.Meaning = "RAM is almost full, so the system moves data to the disk. The disk is many times slower and you feel it with every click."
		by = func(p record.Proc) uint32 { return p.Mem }
		uses = func(p record.Proc) string { return decimal(float64(p.Mem)/1024) + " GB of RAM" }
		result.Steps = append(result.Steps, "Close programs from the list that you don't need now, and unneeded browser tabs.", "If this happens every day, turn off unneeded programs in Optimize, Startup or add RAM.")
	case disk.Full:
		full = "disk"
		result.State, result.Title = Slow, "The disk is the bottleneck"
		result.Meaning = "The disk works almost without a break, so everything that wants to load something waits in line."
		by = func(p record.Proc) uint32 { return p.Disk }
		uses = func(p record.Proc) string { return decimal(float64(p.Disk)/1024) + " MB/s" }
		result.Steps = append(result.Steps, "If this is a download, an update or a scan, wait until it finishes.", "If the disk is busy although little data moves, check its health in Settings, Access, Deep scan.")
	case cpuHot || cardHot:
		full = "heat"
		result.State, result.Title = Slow, "Temperature is the bottleneck"
		result.Meaning = "The hardware is at its temperature limit, where it usually slows itself down."
		result.Steps = append(result.Steps, "Check the fans and dust.", "Compare the temperatures in System, Sensors with a day when it was fine.")
	case cpu.Full:
		full = "cpu"
		result.State, result.Title = Slow, "The CPU is the bottleneck"
		result.Meaning = "The CPU is almost fully busy, so programs wait for their turn."
		result.Steps = append(result.Steps, "If a program on the list is doing something you asked for, such as rendering, this is normal.", "If not, close it and see whether that helped.")
	case late:
		full = "lag"
		result.State, result.Title = Slow, "The system stutters although nothing is busy"
		result.Meaning = "Blackbox wasn't getting its time although the CPU, RAM and disk have room to spare. This is what waiting for a driver, disk or network looks like."
		result.Causes = append(result.Causes, Cause{"A driver or USB device", Possible, "It blocks the system but doesn't show up in program usage."}, Cause{"A disk that sometimes doesn't respond", Possible, "The Event Log usually has disk entries then."})
		result.Steps = append(result.Steps, "Go to System, Event Log and look for disk or driver entries from the same minute.", "Try unplugging USB devices you can do without.")
	case load.GPU >= fullGPU:
		full = "gpu"
		result.State, result.Title = Busy, "The GPU is working flat out"
		result.Meaning = "In a game this is normal: the card delivers as many frames as it can. The rest of the computer has room to spare."
		result.Steps = append(result.Steps, "If there aren't enough frames, lower the graphics settings or resolution.")
	default:
		result.State, result.Title = Fine, "Nothing is holding the computer back right now"
		result.Meaning = "The CPU, RAM, disk and system had room to spare in the last 2 minutes."
		load.single(&result, threads)
		result.Steps = append(result.Steps, "Do whatever feels slow and check again while it's happening.", "If only one website or online game is slow, the network or the server may be the reason.")
	}
	if space.Full {
		result.Causes = append(result.Causes, Cause{"Low space on the system disk", Possible, "The system needs spare room for temporary files, updates and virtual memory."})
		result.Steps = append(result.Steps, "Free up space in Optimize, Storage.")
	}
	if full != "" && full != "gpu" {
		load.blame(&result, usual, by, uses)
	}
	result.Unknown = "The measurement shows what is busy and who uses it the most. It doesn't say whether the program is doing something useful."
	return result
}

// single recognizes a program that uses one thread to the full. The whole CPU looks free then, and the program is slow anyway.
func (load Load) single(result *Slowdown, threads int) {
	for _, proc := range load.Procs {
		if one := 1000 / max(threads, 1); proc.Name == load.Front && threads >= 4 && int(proc.CPU) >= one*85/100 && int(proc.CPU) <= one*130/100 {
			result.Causes = append(result.Causes, Cause{plain(proc.Name) + " uses one CPU thread to the full", Possible,
				fmt.Sprintf("It uses %s, and one of %d threads is exactly %s. A program like this won't speed up, although the rest of the CPU is free.", share(int(proc.CPU)), threads, share(one))})
		}
	}
}

func (load Load) blame(result *Slowdown, usual Usual, by func(record.Proc) uint32, uses func(record.Proc) string) {
	procs := slices.Clone(load.Procs)
	slices.SortStableFunc(procs, func(a, b record.Proc) int { return cmp.Compare(by(b), by(a)) })
	for _, proc := range procs[:min(len(procs), mostCulprits)] {
		if by(proc) == 0 {
			continue
		}
		culprit := Culprit{Name: proc.Name, Uses: uses(proc), Front: proc.Name == load.Front}
		if before, known := usual.Procs[proc.Name]; known {
			culprit.Usual = uses(before)
			if len(result.Causes) == 0 && by(proc) >= unusual*max(by(before), 1) && by(proc) >= 100 {
				result.Causes = append(result.Causes, Cause{plain(proc.Name) + " uses much more than usual", Strong,
					"Now " + uses(proc) + ", against an average of " + uses(before) + " this week."})
			}
		} else if usual.Known && len(result.Causes) == 0 {
			result.Causes = append(result.Causes, Cause{"Program " + plain(proc.Name), Possible, "It uses the most, and it hadn't stood out once this week."})
		}
		result.Culprits = append(result.Culprits, culprit)
	}
	if len(result.Causes) == 0 && len(result.Culprits) > 0 {
		result.Causes = append(result.Causes, Cause{"Program " + plain(result.Culprits[0].Name), Possible, "It uses the most right now, but that's typical for it."})
	}
}
