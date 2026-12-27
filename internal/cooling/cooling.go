// Package cooling steruje wentylatorami i pompami.
//
// Kolejność ważności jest stała: najpierw bezpieczeństwo, potem cisza. Gorący albo milczący czujnik znaczy pełną prędkość,
// a błąd, zawieszenie, uśpienie i zamknięcie oddają sterowanie BIOS-owi. Pilnuje tego osobny proces (guard).
// Ten sam silnik liczy podgląd krzywej na nagranych temperaturach, więc podgląd nie może obiecać czegoś innego niż sterowanie.
package cooling

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"time"
)

type Role string

const (
	RoleCPU     Role = "cpu"
	RoleGPU     Role = "gpu"
	RoleIntake  Role = "intake"
	RoleExhaust Role = "exhaust"
	RolePump    Role = "pump"
	RoleOther   Role = "other"
)

var roles = []Role{RoleCPU, RoleGPU, RoleIntake, RoleExhaust, RolePump, RoleOther}

type Profile string

const (
	Silent Profile = "silent"
	Normal Profile = "normal"
	Gaming Profile = "gaming"
)

var Profiles = []Profile{Silent, Normal, Gaming}

const (
	PumpFloor = 70 // procent; pompa na wolnych obrotach chłodzi gorzej i głośniej, więc nie ma czego oszczędzać
	CPUFloor  = 20
	HotFrom   = 80.0 // °C, od tej nic nie może stać, a pomiary są przerywane
	HotFull   = 90.0 // °C, od tej jest pełna prędkość
	hotLeast  = 60   // procent przy HotFrom
	warmFrom  = 70.0 // °C, minimum narasta stopniowo, bo próg z uskokiem kazałby wentylatorowi skakać wokół niego
	warmLeast = 20

	hysteresis  = 3.0 // °C, o tyle musi spaść temperatura, żeby wentylator zwolnił
	riseTime    = 4.0 // sekundy, w których wygładza się wzrost temperatury
	fallTime    = 12.0
	rampUp      = 8.0 // procent na sekundę
	rampDown    = 2.0
	kickTime    = 2 * time.Second // tyle trwa mocniejsze ruszenie z miejsca
	kickMore    = 15
	Audible     = 5 // zmiana o tyle procent jest już słyszalna
	mostPoints  = 12
	mostSources = 6
	mostFans    = 24
)

// Point to punkt krzywej: przy jakiej temperaturze jaka prędkość.
type Point struct {
	T float64 `json:"t"` // °C
	P float64 `json:"p"` // procent
}

// Mix mówi, co zrobić z kilkoma czujnikami.
type Mix string

const (
	Hottest Mix = "max"
	Average Mix = "mean"
)

// Fan to ustawienia jednego złącza.
type Fan struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Role        Role                `json:"role"`
	On          bool                `json:"on"` // Blackbox steruje tylko tymi, resztą nadal BIOS
	Sources     []string            `json:"sources"`
	Mix         Mix                 `json:"mix"`
	Curves      map[Profile][]Point `json:"curves"`
	MayStop     bool                `json:"mayStop"` // wolno mu stanąć na chłodnym komputerze; nigdy CPU ani pompa
	Calibration *Calibration        `json:"calibration"`
}

// Calibration to zmierzone możliwości wentylatora.
type Calibration struct {
	At    time.Time `json:"at"`
	Steps []Step    `json:"steps"` // od najwolniejszego
	Start int       `json:"start"` // od ilu procent rusza z miejsca
	Stall int       `json:"stall"` // przy ilu procentach staje, zero gdy nie stanął
	Most  int       `json:"most"`  // najwyższe RPM
}

type Step struct {
	P   int `json:"p"`
	RPM int `json:"rpm"`
}

// Config to wszystko, co wybiera użytkownik.
type Config struct {
	On      bool               `json:"on"`
	Profile Profile            `json:"profile"`
	Fans    []Fan              `json:"fans"`
	Games   map[string]Profile `json:"games"` // plik programu → profil na czas jego działania
}

var (
	fanID    = regexp.MustCompile(`^[a-z0-9]{1,16}(:[A-Za-z0-9_.-]{1,40}){1,2}$`)
	sourceID = regexp.MustCompile(`^(cpu|gpu|board/[^\x00-\x1f]{1,60})$`)
	gameName = regexp.MustCompile(`^[^\x00-\x1f/\\]{1,120}$`)
)

// Check odrzuca ustawienia, których nie wolno użyć. Wywołuje go okno, ale liczy się to, że wywołuje go też usługa.
func (c Config) Check() error {
	if !slices.Contains(Profiles, c.Profile) {
		return errors.New("nieznany profil")
	}
	if len(c.Fans) > mostFans || len(c.Games) > 200 {
		return errors.New("za dużo pozycji")
	}
	seen := map[string]bool{}
	for _, fan := range c.Fans {
		if !fanID.MatchString(fan.ID) || seen[fan.ID] {
			return errors.New("nieznany wentylator")
		}
		seen[fan.ID] = true
		if err := fan.check(); err != nil {
			return fmt.Errorf("%s: %w", fan.Name, err)
		}
	}
	for name, profile := range c.Games {
		if !gameName.MatchString(name) || !slices.Contains(Profiles, profile) {
			return errors.New("zły profil gry")
		}
	}
	return nil
}

func (f Fan) check() error {
	if !slices.Contains(roles, f.Role) || len([]rune(f.Name)) > 60 {
		return errors.New("zły opis")
	}
	if f.MayStop && (f.Role == RoleCPU || f.Role == RolePump) {
		return errors.New("wentylator CPU i pompa nie mogą się zatrzymywać")
	}
	if len(f.Sources) == 0 || len(f.Sources) > mostSources || slices.ContainsFunc(f.Sources, func(id string) bool { return !sourceID.MatchString(id) }) {
		return errors.New("wybierz od jednego do sześciu czujników")
	}
	if f.Mix != Hottest && f.Mix != Average {
		return errors.New("zły sposób łączenia czujników")
	}
	for _, profile := range Profiles {
		curve := f.Curves[profile]
		if len(curve) < 2 || len(curve) > mostPoints {
			return errors.New("krzywa potrzebuje od 2 do 12 punktów")
		}
		for i, point := range curve {
			if !(point.T >= 0 && point.T <= 110 && point.P >= 0 && point.P <= 100) { // tak odpada też NaN
				return errors.New("punkt krzywej jest poza zakresem")
			}
			if i > 0 && (point.T <= curve[i-1].T || point.P < curve[i-1].P) {
				return errors.New("krzywa nie może opadać")
			}
		}
	}
	if c := f.Calibration; c != nil {
		if c.Start < 0 || c.Start > 100 || c.Stall < 0 || c.Stall > 100 || len(c.Steps) > 40 {
			return errors.New("zły zapis kalibracji")
		}
	}
	return nil
}

// Least to najniższa prędkość, z jaką ten wentylator wolno kręcić.
func (f Fan) Least() float64 {
	least := 0.0
	if f.Calibration != nil {
		least = float64(max(f.Calibration.Start, f.Calibration.Stall))
	}
	switch f.Role {
	case RolePump:
		return max(least, PumpFloor)
	case RoleCPU:
		return max(least, CPUFloor)
	}
	if f.Calibration == nil && !f.MayStop {
		return CPUFloor // bez kalibracji nie wiadomo, kiedy stanie, więc nie schodzi niżej
	}
	return least
}

// Floor to minimum narzucone przez temperaturę, niezależnie od krzywej.
func Floor(degrees float64) float64 {
	switch {
	case degrees >= HotFull:
		return 100
	case degrees >= HotFrom:
		return hotLeast + (100-hotLeast)*(degrees-HotFrom)/(HotFull-HotFrom)
	case degrees >= warmFrom:
		return warmLeast + (hotLeast-warmLeast)*(degrees-warmFrom)/(HotFrom-warmFrom)
	}
	return 0
}

// At czyta krzywą. Przed pierwszym i za ostatnim punktem jest płaska.
func At(curve []Point, degrees float64) float64 {
	if len(curve) == 0 {
		return 100
	}
	for i, point := range curve {
		if degrees < point.T {
			if i == 0 {
				return point.P
			}
			before := curve[i-1]
			return before.P + (point.P-before.P)*(degrees-before.T)/(point.T-before.T)
		}
	}
	return curve[len(curve)-1].P
}

// Target to prędkość dla ustalonej temperatury, po wszystkich zabezpieczeniach.
func (f Fan) Target(profile Profile, degrees float64) float64 {
	wanted := max(At(f.Curves[profile], degrees), Floor(degrees))
	least := f.Least()
	if wanted >= least {
		return min(wanted, 100)
	}
	if f.MayStop && wanted < least/2+0.5 && degrees < warmFrom { // poniżej punktu startu są tylko dwie uczciwe możliwości
		return 0
	}
	return least
}

// Engine pamięta to, czego potrzebują histereza i łagodne zmiany.
type Engine struct {
	smooth  float64
	held    float64
	speed   float64
	kick    time.Time
	last    time.Time
	started bool
}

// Next liczy prędkość na tę chwilę. Bez znanej temperatury zawsze pełna.
func (e *Engine) Next(fan Fan, profile Profile, temperatures map[string]float64, now time.Time) float64 {
	degrees, known := mix(fan, temperatures)
	seconds := now.Sub(e.last).Seconds()
	e.last = now
	if !known {
		e.started, e.speed = false, 100
		return 100
	}
	if !e.started || seconds <= 0 || seconds > 60 {
		e.started = true
		e.smooth, e.held = degrees, degrees
		if e.speed == 0 {
			e.speed = fan.Target(profile, degrees)
		}
		seconds = 1
	}
	window := riseTime
	if degrees < e.smooth {
		window = fallTime
	}
	e.smooth += (degrees - e.smooth) * (1 - math.Exp(-seconds/window))
	e.held = max(e.held, e.smooth)
	e.held = min(e.held, e.smooth+hysteresis)

	target := fan.Target(profile, e.held)
	if degrees >= HotFull { // tu nie ma czasu na wygładzanie
		e.speed = 100
		return 100
	}
	if e.speed == 0 && target > 0 {
		e.kick = now.Add(kickTime)
	}
	if now.Before(e.kick) { // z miejsca wentylator potrzebuje więcej niż w ruchu
		e.speed = min(100, max(target, fan.Least()+kickMore))
		return e.speed
	}
	switch {
	case target > e.speed:
		e.speed = min(target, e.speed+rampUp*seconds)
	case target < e.speed:
		e.speed = max(target, e.speed-rampDown*seconds)
	}
	if least := fan.Least(); e.speed > 0 && e.speed < least {
		e.speed = least
		if target == 0 {
			e.speed = 0
		}
	}
	return e.speed
}

// Degrees podaje temperaturę, na którą wentylator teraz patrzy.
func Degrees(fan Fan, temperatures map[string]float64) (float64, bool) { return mix(fan, temperatures) }

// mix łączy czujniki. Brak któregokolwiek znaczy brak całości, bo średnia bez gorącego czujnika byłaby kłamstwem.
func mix(fan Fan, temperatures map[string]float64) (float64, bool) {
	total, hottest := 0.0, math.Inf(-1)
	for _, source := range fan.Sources {
		value, known := temperatures[source]
		if !known || !(value > -40 && value < 150) {
			return 0, false
		}
		total += value
		hottest = max(hottest, value)
	}
	if len(fan.Sources) == 0 {
		return 0, false
	}
	if fan.Mix == Average && hottest < HotFrom { // gorący czujnik nie może się schować za chłodnym
		return total / float64(len(fan.Sources)), true
	}
	return hottest, true
}

// RPM szacuje obroty z kalibracji.
func (c *Calibration) RPM(percent float64) int {
	if c == nil || len(c.Steps) == 0 {
		return 0
	}
	if percent <= 0 || c.Stall > 0 && percent < float64(c.Stall) {
		return 0
	}
	for i, step := range c.Steps {
		if percent <= float64(step.P) {
			if i == 0 {
				return step.RPM
			}
			before := c.Steps[i-1]
			return before.RPM + int(float64(step.RPM-before.RPM)*(percent-float64(before.P))/float64(step.P-before.P))
		}
	}
	return c.Steps[len(c.Steps)-1].RPM
}

// Usual to krzywe na początek. `calm` od 0 (cicho) do 1 (chłodno) przesuwa całość.
func Usual(role Role, calm float64) []Point {
	calm = min(1, max(0, calm))
	least := 25 + 20*calm
	switch role {
	case RolePump:
		return []Point{{30, PumpFloor + math.Round(15*calm)}, {60, 80 + math.Round(15*calm)}, {75, 100}}
	case RoleGPU:
		least = 30 + 15*calm
	}
	from := 48 - 14*calm
	return []Point{
		{math.Round(from), math.Round(least)}, {math.Round(from + 16), math.Round(least + 15 + 5*calm)},
		{math.Round(from + 28), math.Round(least + 32 + 8*calm)}, {math.Round(88 - 8*calm), 100},
	}
}

// Fresh to ustawienia nowego wentylatora: jeszcze nim nie steruje, ale krzywe są gotowe.
func Fresh(channel Channel) Fan {
	fan := Fan{ID: channel.ID, Name: channel.Name, Role: channel.Role, Mix: Hottest, Sources: []string{"cpu"}, Curves: map[Profile][]Point{}}
	switch channel.Role {
	case RoleGPU:
		fan.Sources = []string{"gpu"}
	case RoleIntake, RoleExhaust, RoleOther:
		if channel.Graphics {
			fan.Sources = []string{"cpu", "gpu"}
		}
	}
	for i, profile := range Profiles {
		fan.Curves[profile] = Usual(fan.Role, float64(i)/2)
	}
	return fan
}
