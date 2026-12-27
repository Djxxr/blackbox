package tune

import (
	"fmt"
	"strings"
	"time"
)

// Display to jeden monitor. Best to najszybsze odświeżanie, jakie umie w obecnej rozdzielczości.
type Display struct {
	Name          string
	Width, Height int
	Now, Best     int // Hz
}

// Stick to jedna kość RAM.
type Stick struct {
	Slot  string
	Size  int // MB
	Speed int // MT/s, z jaką naprawdę działa
	Rated int // MT/s, na ile pozwala według własnego opisu
	Basic int // MT/s, od których zwykle zaczyna się profil XMP albo EXPO; 0 dla starszych typów
}

// Device to urządzenie, które według Windowsa nie działa jak trzeba.
type Device struct {
	Name     string
	NoDriver bool
	Code     int // ten sam numer co w Menedżerze urządzeń
}

// Facts to wszystko, na czym opiera się Check. Zero albo nil znaczy, że nie udało się tego sprawdzić.
type Facts struct {
	Displays        []Display
	Sticks          []Stick
	Slots           int
	Uptime          time.Duration
	RestartPending  bool
	PlanSaver       bool
	Portable        bool
	NoPagefile      bool
	MemoryIntegrity *bool
	GameDriverAge   time.Duration
	Broken          []Device
	Updated         time.Time // ostatnia aktualizacja Windowsa

	// To dokłada Blackbox z własnych nagrań.
	Free         float64 // część wolnego miejsca na dysku systemowym
	Hardware     int     // poważne issues sprzętowe z ostatnich 2 tygodni
	Hot          []string
	FreezeDays   int // w ilu dniach z ostatnich 7 był freeze
	IdleStartup  []string
	IdleMemory   int // MB zajmowane przez programy z IdleStartup
	UsualMemory  int // promile RAM-u, zwykle
	KnownStartup bool
}

type Tone string

const (
	First  Tone = "first"  // tym zająć się najpierw
	Advice Tone = "advice" // warto poprawić
	Info   Tone = "info"   // dobrze wiedzieć
	Good   Tone = "good"
)

// Finding to jeden sprawdzony punkt.
type Finding struct {
	ID    string `json:"id"`
	Tone  Tone   `json:"tone"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Link  string `json:"link"` // miejsce w oknie albo nazwa ekranu Ustawień systemu
	Label string `json:"label"`
}

const (
	tightDisk    = 0.12
	longUptime   = 7 * 24 * time.Hour
	oldDriver    = 365 * 24 * time.Hour
	fullMemory   = 800
	slowerByHz   = 5
	freezesMany  = 3
	slowerRAM    = 100
	longNoUpdate = 45 * 24 * time.Hour
)

// Check zamienia fakty na listę: co poprawić, a co jest w porządku.
func (f Facts) Check() []Finding {
	var findings []Finding
	add := func(id string, tone Tone, title, text, link, label string) {
		findings = append(findings, Finding{id, tone, title, text, link, label})
	}
	if f.Hardware > 0 {
		add("stability", First, "Najpierw stabilność, potem szybkość", "W ostatnich 2 tygodniach sprzęt zgłosił poważny błąd albo był Blue Screen. Przyspieszanie niestabilnego komputera tylko utrudni znalezienie przyczyny.", "#issues", "Zobacz Issues")
	}
	if f.Free > 0 {
		if f.Free < tightDisk {
			add("space", Advice, fmt.Sprintf("Na dysku systemowym zostało %.0f%%", f.Free*100), "SSD zwalnia, gdy jest prawie pełny, a Windows potrzebuje zapasu na aktualizacje i pliki tymczasowe. Dobrze mieć przynajmniej 15%.", "#optimize/storage", "Zwolnij miejsce")
		} else {
			add("space", Good, "Na dysku systemowym jest zapas", fmt.Sprintf("Wolne jest %.0f%%.", f.Free*100), "", "")
		}
	}
	fine := 0
	for _, display := range f.Displays {
		if display.Best-display.Now >= slowerByHz {
			add("refresh:"+display.Name, Advice, fmt.Sprintf("Monitor %s działa na %d Hz, a umie %d Hz", display.Name, display.Now, display.Best),
				fmt.Sprintf("Przy %d×%d da się włączyć szybsze odświeżanie. To najbardziej widoczna zmiana na całej tej liście i nic nie kosztuje.", display.Width, display.Height), "ms-settings:display-advanced", "Otwórz ustawienia ekranu")
		} else {
			fine++
		}
	}
	if fine > 0 && fine == len(f.Displays) {
		var list []string
		for _, display := range f.Displays {
			list = append(list, fmt.Sprintf("%s: %d×%d, %d Hz", display.Name, display.Width, display.Height, display.Now))
		}
		add("refresh", Good, "Odświeżanie ekranu jest najwyższe", strings.Join(list, "; ")+".", "", "")
	}
	f.memory(add)
	if f.RestartPending {
		add("restart", Advice, "Windows czeka na restart", "Aktualizacja albo instalator nie dokończył pracy. Do tego czasu część plików jest w starej wersji.", "", "")
	} else if f.Uptime > longUptime {
		add("uptime", Info, fmt.Sprintf("Komputer działa bez restartu od %d dni", int(f.Uptime.Hours()/24)), "Zwykłe „Zamknij” z włączonym Fast Startup nie liczy się jako restart. Jeśli coś zaczęło mulić, wybierz „Uruchom ponownie”.", "", "")
	}
	if f.PlanSaver && !f.Portable {
		add("plan", Advice, "Działa oszczędny plan zasilania", "W komputerze stacjonarnym tylko spowalnia CPU.", "#optimize/tuning", "Zmień plan")
	}
	if f.NoPagefile {
		add("pagefile", Advice, "Pagefile jest wyłączony", "To popularna rada, która szkodzi. Gdy zabraknie RAM-u, programy się zamkną, a po Blue Screen nie będzie minidumpa.", "", "")
	}
	if len(f.Hot) > 0 {
		add("heat", Advice, "Sprzęt dochodzi do granicy temperatury: "+strings.Join(f.Hot, ", "), "Wtedy sam zwalnia i żadne ustawienie tego nie naprawi. Pomoże czyszczenie i lepszy przepływ powietrza.", "#hardware/sensors", "Zobacz czujniki")
	}
	if len(f.IdleStartup) > 0 {
		shown := f.IdleStartup[:min(len(f.IdleStartup), 4)]
		add("startup", Advice, fmt.Sprintf("Startują z systemem, choć nikt ich nie otwiera: %s", strings.Join(shown, ", ")), fmt.Sprintf("W tym tygodniu ani razu nie były na pierwszym planie, a razem zajmują około %d MB RAM-u. Jeśli mają działać w tle, zostaw je.", f.IdleMemory), "#apps/startup", "Przejrzyj Startup")
	} else if f.KnownStartup {
		add("startup", Good, "Startup nie ma nic zbędnego", "Programy, które startują z systemem, są lekkie albo naprawdę ich używasz.", "", "")
	}
	if f.FreezeDays >= freezesMany {
		add("freeze", Advice, fmt.Sprintf("Freeze zdarzał się w %d z ostatnich 7 dni", f.FreezeDays), "Zanim coś zmienisz, zobacz, co wtedy pracowało.", "#optimize/slowdown", "Zobacz Slowdown")
	}
	if f.GameDriverAge > oldDriver {
		add("driver", Info, fmt.Sprintf("Sterownik GPU ma ponad %d mies.", int(f.GameDriverAge.Hours()/24/30)), "Nowszy ma sens, gdy grasz w nowe gry albo coś się zacina. Jeśli wszystko działa, nie trzeba go ruszać.", "", "")
	}
	f.devices(add)
	if age := time.Since(f.Updated); !f.Updated.IsZero() && age > longNoUpdate {
		add("updates", Advice, fmt.Sprintf("Ostatnia aktualizacja Windowsa była %d dni temu", int(age.Hours()/24)), "Poprawki zabezpieczeń wychodzą co miesiąc. Przy okazji Windows Update dobiera brakujące sterowniki.", "ms-settings:windowsupdate", "Otwórz Windows Update")
	}
	if f.MemoryIntegrity != nil {
		if *f.MemoryIntegrity {
			add("integrity", Info, "Memory Integrity jest włączone", "Chroni kernel przed złymi sterownikami i w części gier kosztuje kilka procent wydajności. Blackbox go nie wyłącza, bo to osłabia ochronę. Decyzja należy do Ciebie.", "windowsdefender://coreisolation", "Otwórz Zabezpieczenia Windows")
		} else {
			add("integrity", Info, "Memory Integrity jest wyłączone", "Gry nie tracą na tym wydajności, ale kernel jest słabiej chroniony przed złymi sterownikami.", "windowsdefender://coreisolation", "Otwórz Zabezpieczenia Windows")
		}
	}
	return findings
}

func (f Facts) devices(add func(id string, tone Tone, title, text, link, label string)) {
	var missing, broken []string
	for _, device := range f.Broken {
		if device.NoDriver {
			missing = append(missing, device.Name)
		} else {
			broken = append(broken, fmt.Sprintf("%s (kod %d)", device.Name, device.Code))
		}
	}
	if len(missing) > 0 {
		add("nodriver", Advice, "Brakuje sterowników: "+strings.Join(missing, ", "), "Zacznij od Windows Update, tam jest większość. Resztę weź ze strony producenta płyty albo laptopa, a nie z programów do sterowników.", "ms-settings:windowsupdate", "Otwórz Windows Update")
	}
	if len(broken) > 0 {
		add("broken", Info, "Windows zgłasza problem z urządzeniem: "+strings.Join(broken, ", "), "Kod jest ten sam co w Menedżerze urządzeń. Jeśli urządzenie działa albo go nie używasz, można to zostawić.", "", "")
	}
}

func (f Facts) memory(add func(id string, tone Tone, title, text, link, label string)) {
	if f.UsualMemory >= fullMemory {
		add("memory", Advice, fmt.Sprintf("RAM jest zwykle zajęty w %d%%", f.UsualMemory/10), "To za mało zapasu. Zacznij od wyłączenia zbędnych programów, a jeśli to nie pomoże, dołóż RAM.", "#apps/processes", "Zobacz, co go zajmuje")
	}
	if len(f.Sticks) == 0 {
		return
	}
	total, speeds := 0, map[int]bool{}
	for _, stick := range f.Sticks {
		total += stick.Size
		speeds[stick.Speed] = true
	}
	text := fmt.Sprintf("Kości: %d, razem %d GB, %d MT/s.", len(f.Sticks), total/1024, f.Sticks[0].Speed)
	switch {
	case len(f.Sticks) == 1 && f.Slots > 1:
		add("ram", Advice, "RAM działa w single channel", text+" Druga taka sama kość podwoi przepustowość. Najbardziej czuć to w grach i na zintegrowanym GPU.", "", "")
	case len(speeds) > 1:
		add("ram", Info, "Kości RAM mają różne prędkości", text+" Wszystkie działają tak wolno jak najwolniejsza.", "", "")
	case f.Sticks[0].Rated > f.Sticks[0].Speed+slowerRAM:
		add("ram", Advice, fmt.Sprintf("RAM działa na %d MT/s, a umie %d", f.Sticks[0].Speed, f.Sticks[0].Rated), "Włącz w BIOS-ie profil XMP albo EXPO. Jeśli komputer zrobi się potem niestabilny, wyłącz go z powrotem.", "", "")
	case !f.Portable && f.Sticks[0].Basic > 0 && f.Sticks[0].Speed <= f.Sticks[0].Basic:
		add("ram", Info, "RAM działa na podstawowej prędkości", text+" Porównaj ją z napisem na kościach albo pudełku. Jeśli tam jest więcej, włącz w BIOS-ie XMP albo EXPO. Samego profilu Windows nie pokazuje.", "", "")
	default:
		add("ram", Good, "RAM działa razem jak trzeba", text, "", "")
	}
}

// basicSpeed to najwyższa prędkość bez profilu XMP albo EXPO, z jaką zwykle startują kości danego typu (kody SMBIOS).
var basicSpeed = map[byte]int{0x1a: 2666, 0x22: 4800}

// parseSticks czyta opis kości z tabel SMBIOS (struktury typu 17).
func parseSticks(data []byte) (sticks []Stick, slots int) {
	for len(data) >= 4 {
		kind, length := data[0], int(data[1])
		if length < 4 || length > len(data) {
			return sticks, slots
		}
		body, rest := data[:length], data[length:]
		// Po strukturze stoją teksty zakończone zerem, a na końcu drugie zero.
		var texts []string
		for {
			end := strings.IndexByte(string(rest), 0)
			if end < 0 {
				return sticks, slots
			}
			if end == 0 {
				rest = rest[1:]
				if len(texts) == 0 && len(rest) > 0 && rest[0] == 0 {
					rest = rest[1:]
				}
				break
			}
			texts = append(texts, string(rest[:end]))
			rest = rest[end+1:]
		}
		if kind == 17 && length >= 0x17 {
			slots++
			word := func(at int) int { return int(body[at]) | int(body[at+1])<<8 }
			size := word(0x0c)
			if size == 0x7fff && length >= 0x20 {
				size = word(0x1c) | word(0x1e)<<16
			}
			speed := word(0x15)
			if length >= 0x22 && word(0x20) != 0 {
				speed = word(0x20)
			}
			if size > 0 && size != 0xffff && size&0x8000 == 0 {
				stick := Stick{Size: size, Speed: speed, Rated: word(0x15), Basic: basicSpeed[body[0x12]]}
				if name := int(body[0x10]); name > 0 && name <= len(texts) {
					stick.Slot = strings.TrimSpace(texts[name-1])
				}
				sticks = append(sticks, stick)
			}
		}
		data = rest
	}
	return sticks, slots
}
