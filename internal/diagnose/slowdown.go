package diagnose

import (
	"cmp"
	"fmt"
	"slices"

	"blackbox/internal/record"
	"blackbox/internal/sensors"
)

// Load to uśrednione pomiary z ostatnich chwil.
type Load struct {
	Samples             int
	CPU, Mem, Disk, GPU int // promile, a -1 to brak pomiaru
	Lag                 int // największe spóźnienie pomiaru, ms
	Late                int // ile pomiarów się spóźniło
	Front               string
	Procs               []record.Proc
}

// Usual to zwykłe zużycie z ostatniego tygodnia. Bez niego nie wiadomo, czy coś jest nietypowe.
type Usual struct {
	Known          bool
	CPU, Mem, Disk int
	Procs          map[string]record.Proc
}

type State string

const (
	Unmeasured State = "unknown"
	Fine       State = "fine"
	Busy       State = "busy" // coś pracuje na pełnych obrotach, ale komputer nadąża
	Slow       State = "slow"
)

// Check to jeden sprawdzony podzespół.
type Check struct {
	Part  Part   `json:"part"`
	Title string `json:"title"`
	Value string `json:"value"`
	Usual string `json:"usual"`
	Level int    `json:"level"` // promile na pasku, a -1 gdy pasek nie ma sensu
	Full  bool   `json:"full"`  // tu jest kłopot
	Note  string `json:"note"`
}

type Culprit struct {
	Name  string `json:"name"`
	Uses  string `json:"uses"`
	Usual string `json:"usual"`
	Front bool   `json:"front"`
}

// Slowdown odpowiada na pytanie, czemu komputer muli w tej chwili.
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
	fullRAM      = 900 // promile
	fullDisk     = 850
	fullCPU      = 850
	fullGPU      = 950
	tightSpace   = 0.1
	mostCulprits = 4
	unusual      = 3 // tyle razy więcej niż zwykle to już nietypowe
)

// Explain szuka wąskiego gardła. `free` to część wolnego miejsca na dysku systemowym, a `threads` to liczba wątków CPU.
func (load Load) Explain(usual Usual, readings []sensors.Reading, free float64, threads int) Slowdown {
	result := Slowdown{Checks: []Check{}, Culprits: []Culprit{}, Causes: []Cause{}, Steps: []string{}}
	if load.Samples < fewSamples {
		result.State, result.Title = Unmeasured, "Jeszcze za mało pomiarów"
		result.Meaning = "Ten test patrzy na ostatnie 2 minuty. Wróć za chwilę."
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
	disk := Check{Part: Disk, Title: "Dysk", Value: share(load.Disk), Usual: typical(usual.Disk), Level: load.Disk, Full: load.Disk >= fullDisk, Note: "czas pracy"}
	result.Checks = append(result.Checks, cpu, ram, disk)
	if load.GPU >= 0 {
		card := Check{Part: GPU, Title: "GPU", Value: share(load.GPU), Level: load.GPU, Full: cardHot}
		if hot, known := sensors.Hottest(readings, sensors.GPU); known {
			card.Note = decimal(hot.Value) + "°C"
		}
		result.Checks = append(result.Checks, card)
	}
	reaction := Check{Part: System, Title: "Reakcja systemu", Value: "na czas", Level: -1, Full: late}
	if late {
		reaction.Value = "opóźnienie " + decimal(float64(load.Lag)/1000) + " s"
	}
	space := Check{Part: Disk, Title: "Miejsce na dysku", Value: fmt.Sprintf("%.0f%% wolne", free*100), Level: int((1 - free) * 1000), Full: free < tightSpace}
	result.Checks = append(result.Checks, reaction, space)

	full := ""
	by := func(p record.Proc) uint32 { return uint32(p.CPU) }
	uses := func(p record.Proc) string { return share(int(p.CPU)) + " CPU" }
	switch {
	case ram.Full:
		full = "ram"
		result.State, result.Title = Slow, "Hamulcem jest RAM"
		result.Meaning = "RAM jest prawie pełny, więc system przenosi dane na dysk. Dysk jest wiele razy wolniejszy i to czuć przy każdym kliknięciu."
		by = func(p record.Proc) uint32 { return p.Mem }
		uses = func(p record.Proc) string { return decimal(float64(p.Mem)/1024) + " GB RAM-u" }
		result.Steps = append(result.Steps, "Zamknij programy z listy, których teraz nie potrzebujesz, i zbędne karty w przeglądarce.", "Jeśli to codzienność, wyłącz zbędne programy w Optimize, Startup albo dołóż RAM.")
	case disk.Full:
		full = "disk"
		result.State, result.Title = Slow, "Hamulcem jest dysk"
		result.Meaning = "Dysk pracuje niemal bez przerwy, więc wszystko, co chce coś wczytać, czeka w kolejce."
		by = func(p record.Proc) uint32 { return p.Disk }
		uses = func(p record.Proc) string { return decimal(float64(p.Disk)/1024) + " MB/s" }
		result.Steps = append(result.Steps, "Jeśli to pobieranie, aktualizacja albo skanowanie, poczekaj, aż się skończy.", "Jeśli dysk jest zajęty mimo małego ruchu, sprawdź jego stan w Settings, Access, Deep scan.")
	case cpuHot || cardHot:
		full = "heat"
		result.State, result.Title = Slow, "Hamulcem jest temperatura"
		result.Meaning = "Sprzęt jest na granicy temperatury, a wtedy zwykle sam zwalnia."
		result.Steps = append(result.Steps, "Sprawdź wentylatory i kurz.", "Porównaj temperatury w System, Sensors z dniem, gdy było dobrze.")
	case cpu.Full:
		full = "cpu"
		result.State, result.Title = Slow, "Hamulcem jest CPU"
		result.Meaning = "CPU jest zajęty prawie w całości, więc programy czekają na swoją kolej."
		result.Steps = append(result.Steps, "Jeśli program z listy robi coś, o co prosisz, np. renderuje, to normalne.", "Jeśli nie, zamknij go i zobacz, czy pomogło.")
	case late:
		full = "lag"
		result.State, result.Title = Slow, "System się zacina, choć nic nie jest zajęte"
		result.Meaning = "Blackbox nie dostawał swojego czasu, mimo że CPU, RAM i dysk mają zapas. Tak wygląda czekanie na sterownik, dysk albo sieć."
		result.Causes = append(result.Causes, Cause{"Sterownik albo urządzenie USB", Possible, "Blokuje system, a nie widać go w zużyciu programów."}, Cause{"Dysk, który chwilami nie odpowiada", Possible, "Wtedy w Event Logu zwykle są wpisy o dysku."})
		result.Steps = append(result.Steps, "Zajrzyj do System, Event Log i poszukaj wpisów o dysku albo sterownikach z tej samej minuty.", "Odłącz na próbę urządzenia USB, bez których się obejdziesz.")
	case load.GPU >= fullGPU:
		full = "gpu"
		result.State, result.Title = Busy, "GPU pracuje na pełnych obrotach"
		result.Meaning = "W grze to normalne: karta daje tyle klatek, ile potrafi. Reszta komputera ma zapas."
		result.Steps = append(result.Steps, "Jeśli klatek jest za mało, zmniejsz ustawienia grafiki albo rozdzielczość.")
	default:
		result.State, result.Title = Fine, "Teraz nic nie hamuje komputera"
		result.Meaning = "CPU, RAM, dysk i system mają zapas w ostatnich 2 minutach."
		load.single(&result, threads)
		result.Steps = append(result.Steps, "Zrób to, przy czym muli, i sprawdź ponownie w trakcie.", "Jeśli muli tylko jedna strona albo gra online, powodem może być sieć albo serwer.")
	}
	if space.Full {
		result.Causes = append(result.Causes, Cause{"Mało miejsca na dysku systemowym", Possible, "System potrzebuje zapasu na pliki tymczasowe, aktualizacje i pamięć wirtualną."})
		result.Steps = append(result.Steps, "Zwolnij miejsce w Optimize, Storage.")
	}
	if full != "" && full != "gpu" {
		load.blame(&result, usual, by, uses)
	}
	result.Unknown = "Pomiar pokazuje, co jest zajęte i kto używa tego najwięcej. Nie mówi, czy program robi coś potrzebnego."
	return result
}

// single rozpoznaje program, który używa jednego wątku do pełna. Cały CPU wygląda wtedy na wolny, a program i tak muli.
func (load Load) single(result *Slowdown, threads int) {
	for _, proc := range load.Procs {
		if one := 1000 / max(threads, 1); proc.Name == load.Front && threads >= 4 && int(proc.CPU) >= one*85/100 && int(proc.CPU) <= one*130/100 {
			result.Causes = append(result.Causes, Cause{"Program " + plain(proc.Name) + " używa jednego wątku CPU do pełna", Possible,
				fmt.Sprintf("Zużywa %s, a jeden z %d wątków to właśnie %s. Taki program nie przyspieszy, choć reszta CPU jest wolna.", share(int(proc.CPU)), threads, share(one))})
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
				result.Causes = append(result.Causes, Cause{"Program " + plain(proc.Name) + " używa dużo więcej niż zwykle", Strong,
					"Teraz " + uses(proc) + ", a średnio w tym tygodniu " + uses(before) + "."})
			}
		} else if usual.Known && len(result.Causes) == 0 {
			result.Causes = append(result.Causes, Cause{"Program " + plain(proc.Name), Possible, "Używa tego najwięcej, a w tym tygodniu nie wyróżniał się ani razu."})
		}
		result.Culprits = append(result.Culprits, culprit)
	}
	if len(result.Causes) == 0 && len(result.Culprits) > 0 {
		result.Causes = append(result.Causes, Cause{"Program " + plain(result.Culprits[0].Name), Possible, "Używa tego teraz najwięcej, ale to dla niego typowe."})
	}
}
