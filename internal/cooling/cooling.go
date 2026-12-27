// Package cooling steruje wentylatorami i pompami.
//
// The order of importance is fixed: safety first, then silence. A hot or silent sensor means full speed,
// and an error, a hang, sleep and closing hand control back to the BIOS. A separate process (guard) watches over this.
// The same engine computes the preview of a curve on recorded temperatures, so the preview can't promise something else than the control does.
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
	PumpFloor = 70 // percent; a slow pump cools worse and louder, so there is nothing to save
	CPUFloor  = 20
	HotFrom   = 80.0 // °C, from here nothing may stand still and measuring is stopped
	HotFull   = 90.0 // °C, from here it is full speed
	hotLeast  = 60   // percent at HotFrom
	warmFrom  = 70.0 // °C, the minimum rises gradually, because a step would make the fan jump around it
	warmLeast = 20

	hysteresis  = 3.0 // °C, the temperature has to drop by this much for the fan to slow down
	riseTime    = 4.0 // seconds over which a rise in temperature is smoothed
	fallTime    = 12.0
	rampUp      = 8.0 // percent per second
	rampDown    = 2.0
	kickTime    = 2 * time.Second // the stronger kick at the start lasts this long
	kickMore    = 15
	Audible     = 5 // a change of this many percent can already be heard
	mostPoints  = 12
	mostSources = 6
	mostFans    = 24
)

// Point is a point of the curve: what speed at what temperature.
type Point struct {
	T float64 `json:"t"` // °C
	P float64 `json:"p"` // percent
}

// Mix says what to do with several sensors.
type Mix string

const (
	Hottest Mix = "max"
	Average Mix = "mean"
)

// Fan is the settings of one header.
type Fan struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Role        Role                `json:"role"`
	On          bool                `json:"on"` // Blackbox controls only these, the BIOS still controls the rest
	Sources     []string            `json:"sources"`
	Mix         Mix                 `json:"mix"`
	Curves      map[Profile][]Point `json:"curves"`
	MayStop     bool                `json:"mayStop"` // may stop on a cool computer; never the CPU or the pump
	Calibration *Calibration        `json:"calibration"`
}

// Calibration is what the fan was measured to be capable of.
type Calibration struct {
	At    time.Time `json:"at"`
	Steps []Step    `json:"steps"` // from the slowest
	Start int       `json:"start"` // the percentage at which it starts
	Stall int       `json:"stall"` // the percentage at which it stalls, zero when it didn't
	Most  int       `json:"most"`  // highest RPM
}

type Step struct {
	P   int `json:"p"`
	RPM int `json:"rpm"`
}

// Config is everything the user chooses.
type Config struct {
	On      bool               `json:"on"`
	Profile Profile            `json:"profile"`
	Fans    []Fan              `json:"fans"`
	Games   map[string]Profile `json:"games"` // program file → profile while it runs
	Trial   bool               `json:"trial"` // a person agreed to try control on a board nobody has confirmed yet
}

var (
	fanID    = regexp.MustCompile(`^[a-z0-9]{1,16}(:[A-Za-z0-9_.-]{1,40}){1,2}$`)
	sourceID = regexp.MustCompile(`^(cpu|gpu|board/[^\x00-\x1f]{1,60})$`)
	gameName = regexp.MustCompile(`^[^\x00-\x1f/\\]{1,120}$`)
)

// Check rejects settings that must not be used. The window calls it, but what counts is that the service calls it too.
func (c Config) Check() error {
	if !slices.Contains(Profiles, c.Profile) {
		return errors.New("unknown profile")
	}
	if len(c.Fans) > mostFans || len(c.Games) > 200 {
		return errors.New("too many items")
	}
	seen := map[string]bool{}
	for _, fan := range c.Fans {
		if !fanID.MatchString(fan.ID) || seen[fan.ID] {
			return errors.New("unknown fan")
		}
		seen[fan.ID] = true
		if err := fan.check(); err != nil {
			return fmt.Errorf("%s: %w", fan.Name, err)
		}
	}
	for name, profile := range c.Games {
		if !gameName.MatchString(name) || !slices.Contains(Profiles, profile) {
			return errors.New("invalid game profile")
		}
	}
	return nil
}

func (f Fan) check() error {
	if !slices.Contains(roles, f.Role) || len([]rune(f.Name)) > 60 {
		return errors.New("invalid description")
	}
	if f.MayStop && (f.Role == RoleCPU || f.Role == RolePump) {
		return errors.New("the CPU fan and the pump can't be allowed to stop")
	}
	if len(f.Sources) == 0 || len(f.Sources) > mostSources || slices.ContainsFunc(f.Sources, func(id string) bool { return !sourceID.MatchString(id) }) {
		return errors.New("choose one to six sensors")
	}
	if f.Mix != Hottest && f.Mix != Average {
		return errors.New("invalid way of combining sensors")
	}
	for _, profile := range Profiles {
		curve := f.Curves[profile]
		if len(curve) < 2 || len(curve) > mostPoints {
			return errors.New("a curve needs 2 to 12 points")
		}
		for i, point := range curve {
			if !(point.T >= 0 && point.T <= 110 && point.P >= 0 && point.P <= 100) { // this drops NaN as well
				return errors.New("a curve point is out of range")
			}
			if i > 0 && (point.T <= curve[i-1].T || point.P < curve[i-1].P) {
				return errors.New("a curve can't go down")
			}
		}
	}
	if c := f.Calibration; c != nil {
		if c.Start < 0 || c.Start > 100 || c.Stall < 0 || c.Stall > 100 || len(c.Steps) > 40 {
			return errors.New("invalid calibration data")
		}
	}
	return nil
}

// Least is the lowest speed at which this fan may spin.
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
		return CPUFloor // without calibration it isn't known when it stalls, so it goes no lower
	}
	return least
}

// Floor is the minimum forced by temperature, whatever the curve says.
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

// At reads the curve. It is flat before the first point and after the last one.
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

// Target is the speed for a steady temperature, after all the safeguards.
func (f Fan) Target(profile Profile, degrees float64) float64 {
	wanted := max(At(f.Curves[profile], degrees), Floor(degrees))
	least := f.Least()
	if wanted >= least {
		return min(wanted, 100)
	}
	if f.MayStop && wanted < least/2+0.5 && degrees < warmFrom { // below the starting point there are only two honest options
		return 0
	}
	return least
}

// Engine remembers what hysteresis and gentle changes need.
type Engine struct {
	smooth  float64
	held    float64
	speed   float64
	kick    time.Time
	last    time.Time
	started bool
}

// Next computes the speed for this moment. Always full without a known temperature.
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
	if degrees >= HotFull { // no time for smoothing here
		e.speed = 100
		return 100
	}
	if e.speed == 0 && target > 0 {
		e.kick = now.Add(kickTime)
	}
	if now.Before(e.kick) { // a standing fan needs more than a spinning one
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

// Degrees gives the temperature the fan is looking at now.
func Degrees(fan Fan, temperatures map[string]float64) (float64, bool) { return mix(fan, temperatures) }

// mix joins the sensors. If any is missing, the whole is missing, because an average without the hot sensor would be a lie.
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
	if fan.Mix == Average && hottest < HotFrom { // a hot sensor can't hide behind a cool one
		return total / float64(len(fan.Sources)), true
	}
	return hottest, true
}

// RPM estimates the speed from calibration.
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

// Usual gives curves to start with. `calm` from 0 (silent) to 1 (cool) shifts the whole.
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

// Fresh is the settings of a new fan: not controlled yet, but the curves are ready.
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
