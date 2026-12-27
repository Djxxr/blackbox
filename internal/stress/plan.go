package stress

import (
	"errors"
	"slices"
	"time"
)

type Part string

const (
	CPU Part = "cpu"
	RAM Part = "ram"
	GPU Part = "gpu"
)

var Parts = []Part{CPU, RAM, GPU}

// Lengths is the test lengths to choose from, in minutes.
var Lengths = []int{10, 30, 120}

// Phase is one stage of the test.
type Phase struct {
	ID      string        `json:"id"`
	Title   string        `json:"title"`
	Note    string        `json:"note"`
	Length  time.Duration `json:"length"` // w JSON-ie nanosekundy
	Window  bool          `json:"window"` // a stage in which the window itself loads the GPU
	work    string
	weight  int
	Outcome string `json:"outcome"` // empty before the end, then "done", "bad" or "skipped"
}

// Plan arranges the stages. Separately, so as to know what failed, and together at the end, because then the power supply gives the most.
func Plan(parts []Part, minutes int) ([]Phase, error) {
	if len(parts) == 0 {
		return nil, errors.New("choose at least one part")
	}
	if !slices.Contains(Lengths, minutes) {
		return nil, errors.New("unknown test length")
	}
	for _, part := range parts {
		if !slices.Contains(Parts, part) {
			return nil, errors.New("unknown part")
		}
	}
	has := func(part Part) bool { return slices.Contains(parts, part) }
	var phases []Phase
	add := func(phase Phase) { phases = append(phases, phase) }
	if has(CPU) {
		add(Phase{ID: "cpu-all", Title: "CPU, all cores", Note: "The most heat and power draw.", work: workAll, weight: 2})
		add(Phase{ID: "cpu-each", Title: "CPU, core by core", Note: "A single core reaches the highest clocks, which is when errors are most likely.", work: workEach, weight: 2})
	}
	if has(RAM) {
		add(Phase{ID: "ram", Title: "RAM", Note: "Fills free RAM and checks whether it gives back the same.", work: workMemory, weight: 3})
	}
	if has(GPU) {
		add(Phase{ID: "gpu", Title: "GPU", Note: "Computes on the card and compares frames.", work: workAwake, weight: 3, Window: true})
	}
	if len(parts) > 1 {
		work := workMixed
		if !has(RAM) {
			work = workAll
		} else if !has(CPU) {
			work = workMemory
		}
		add(Phase{ID: "together", Title: "Everything at once", Note: "Checks the power supply and cooling of the whole computer.", work: work, weight: 2, Window: has(GPU)})
	}
	total := 0
	for _, phase := range phases {
		total += phase.weight
	}
	for i := range phases {
		phases[i].Length = (time.Duration(minutes) * time.Minute * time.Duration(phases[i].weight) / time.Duration(total)).Round(time.Second)
	}
	return phases, nil
}
