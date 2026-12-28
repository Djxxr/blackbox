package cooling

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

type Channel struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Role     Role   `json:"role"`
	Graphics bool   `json:"graphics"`
}

type Now struct {
	Temperatures map[string]float64
	RPM          map[string]int
	Duty         map[string]float64
}

type Board interface {
	Name() string
	Channels() []Channel
	Read() (Now, error)
	Set(id string, percent float64) error
	// Release hands everything back to the BIOS. It must work also when nothing has been changed yet.
	Release() error
	Memory() []byte
}

var ErrFixed = errors.New("the driver doesn't allow it to be controlled, so the card keeps controlling it")

type Phase string

const (
	Watching    Phase = "watching"
	Driving     Phase = "driving"
	Asleep      Phase = "asleep"
	Finding     Phase = "finding"
	Calibrating Phase = "calibrating"
	Halted      Phase = "halted"
)

type Live struct {
	ID      string  `json:"id"`
	RPM     int     `json:"rpm"`
	Turns   bool    `json:"turns"`
	Duty    float64 `json:"duty"` // -1 when the BIOS sets the speed and it can't be read
	Driven  bool    `json:"driven"`
	Degrees float64 `json:"degrees"`
	Known   bool    `json:"known"`
	Problem string  `json:"problem"`
}

type State struct {
	Version      string             `json:"version"`
	Board        string             `json:"board"`
	Phase        Phase              `json:"phase"`
	Problem      string             `json:"problem"`
	Guarded      bool               `json:"guarded"`
	Channels     []Channel          `json:"channels"`
	Live         []Live             `json:"live"`
	Temperatures map[string]float64 `json:"temperatures"`
	Config       Config             `json:"config"`
	Profile      Profile            `json:"profile"`
	Game         string             `json:"game"`
	Job          *Job               `json:"job"`
	Untested     bool               `json:"untested"`
	At           time.Time          `json:"at"`
}

type Job struct {
	Fan     string `json:"fan"`
	Phase   Phase  `json:"phase"`
	Percent int    `json:"percent"`
	Duty    int    `json:"duty"`
	Steps   []Step `json:"steps"`
}

type Trace struct {
	At           int64              `json:"at"`
	Temperatures map[string]float64 `json:"temperatures"`
	Duty         map[string]float64 `json:"duty"`
}

func (c *Controller) Trail() []Trace {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return slices.Clone(c.trail)
}

const (
	traceEvery   = 3 * time.Second
	traceKept    = 100
	Tick         = time.Second
	readFailures = 3
	stallAfter   = 6 * time.Second
	wrongDuty    = 4.0 // a difference of this many percent is still the chip's rounding
	fightLimit   = 5
	gameLease    = 45 * time.Second
	findTime     = 6 * time.Second
	settle       = 5 * time.Second
	tooHot       = 75.0
)

type Controller struct {
	Version string
	// Guard starts guarding and returns a handle. Without the guard, control doesn't start.
	Guard func(memory []byte) (Guarding, error)
	Keep  func(Config) error
	Log   func(string)

	mutex    sync.Mutex
	board    Board
	config   Config
	phase    Phase
	problem  string
	guard    Guarding
	engines  map[string]*Engine
	now      Now
	at       time.Time
	failed   int
	fights   map[string]int
	still    map[string]time.Time
	sent     map[string]float64
	troubles map[string]string
	trail    []Trace
	traced   time.Time
	game     string
	gameEnds time.Time
	job      *job
}

type Guarding interface {
	Beat() error
	Close()
}

type job struct {
	Job
	since time.Time
	base  float64
}

func NewController(board Board, config Config) *Controller {
	c := &Controller{board: board, phase: Watching, engines: map[string]*Engine{}, fights: map[string]int{}, still: map[string]time.Time{}, sent: map[string]float64{}, troubles: map[string]string{}}
	c.config = c.complete(config)
	return c
}

func (c *Controller) complete(config Config) Config {
	if config.Check() != nil {
		config = Config{Profile: Normal}
	}
	fans := []Fan{}
	for _, channel := range c.board.Channels() {
		at := slices.IndexFunc(config.Fans, func(fan Fan) bool { return fan.ID == channel.ID })
		if at < 0 {
			fans = append(fans, Fresh(channel))
			continue
		}
		fans = append(fans, config.Fans[at])
	}
	config.Fans = fans
	if config.Games == nil {
		config.Games = map[string]Profile{}
	}
	return config
}

func (c *Controller) State() State {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	state := State{Untested: c.untested(), Version: c.Version, Board: c.board.Name(), Phase: c.phase, Problem: c.problem, Guarded: c.guard != nil, Channels: append([]Channel{}, c.board.Channels()...),
		Live: []Live{}, Temperatures: map[string]float64{}, Config: c.config, Profile: c.profile(), At: c.at}
	state.Config.Fans = slices.Clone(c.config.Fans)
	if state.Profile != c.config.Profile {
		state.Game = c.game
	}
	for id, value := range c.now.Temperatures {
		state.Temperatures[id] = value
	}
	for _, fan := range c.config.Fans {
		rpm, turns := c.now.RPM[fan.ID]
		degrees, known := mix(fan, c.now.Temperatures)
		if !known {
			degrees = 0
		}
		duty, set := c.now.Duty[fan.ID]
		if !set {
			duty = -1
		}
		state.Live = append(state.Live, Live{ID: fan.ID, RPM: rpm, Turns: turns, Duty: duty, Driven: c.guard != nil && fan.On, Degrees: degrees, Known: known, Problem: c.troubles[fan.ID]})
	}
	if c.job != nil {
		copied := c.job.Job
		copied.Steps = slices.Clone(copied.Steps)
		state.Job = &copied
	}
	return state
}

func (c *Controller) profile() Profile {
	if c.game != "" && time.Now().Before(c.gameEnds) {
		if profile, known := c.config.Games[c.game]; known {
			return profile
		}
	}
	return c.config.Profile
}

func (c *Controller) Configure(config Config) error {
	if err := config.Check(); err != nil {
		return err
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.job != nil {
		return errors.New("finish or cancel the calibration first")
	}
	if config.On && !config.Trial && c.untested() {
		return errUntested
	}
	before := c.config
	c.config = c.complete(config)
	for i, fan := range c.config.Fans {
		if at := slices.IndexFunc(before.Fans, func(old Fan) bool { return old.ID == fan.ID }); at >= 0 {
			c.config.Fans[i].Calibration = before.Fans[at].Calibration
		}
	}
	if c.config.On && !before.On || c.config.On && c.phase == Halted {
		c.problem = ""
		if err := c.take(); err != nil {
			c.config.On = false
			return errors.Join(err, c.keep())
		}
	} else if !c.config.On {
		c.release(Watching, "")
	}
	return c.keep()
}

var errUntested = errors.New("nobody has confirmed fan control on this board yet, so it needs a separate approval")

func (c *Controller) untested() bool {
	board, ok := c.board.(interface{ Untested() bool })
	return ok && board.Untested()
}

func (c *Controller) keep() error {
	if c.Keep == nil {
		return nil
	}
	return c.Keep(c.config)
}

func (c *Controller) take() error {
	if c.guard != nil {
		return nil
	}
	now, err := c.board.Read()
	if err != nil {
		return fmt.Errorf("the board isn't responding: %w", err)
	}
	if len(now.Temperatures) == 0 {
		return errors.New("there is no temperature sensor, so there is nothing to base a curve on")
	}
	guard, err := c.Guard(c.board.Memory())
	if err != nil {
		return fmt.Errorf("the watchdog didn't start: %w", err)
	}
	c.guard, c.phase = guard, Driving
	c.failed = 0
	clear(c.engines)
	clear(c.fights)
	clear(c.still)
	clear(c.sent)
	clear(c.troubles)
	return nil
}

func (c *Controller) release(phase Phase, problem string) {
	c.phase, c.problem, c.job = phase, problem, nil
	clear(c.troubles)
	if c.guard == nil {
		return
	}
	var err error
	for range 5 {
		if err = c.board.Release(); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil { // the guard has its own connection, so its silence is now the last resort
		c.log("Handing back control failed, the watchdog is trying: " + err.Error())
		c.guard = nil
		c.phase, c.problem = Halted, "The driver didn't accept handing back control. Restart the computer."
		return
	}
	c.guard.Close()
	c.guard = nil
	if problem != "" {
		c.log("Control went back to the BIOS: " + problem)
	}
}

func (c *Controller) log(text string) {
	if c.Log != nil {
		c.Log(text)
	}
}

func (c *Controller) Close() {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.release(Watching, "")
}

func (c *Controller) Sleep() {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.guard != nil {
		c.release(Asleep, "")
	}
}

func (c *Controller) Wake() {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.phase != Asleep {
		return
	}
	c.phase = Watching
	if c.config.On {
		if err := c.take(); err != nil {
			c.release(Halted, err.Error())
		}
	}
}

func (c *Controller) Game(name string) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.game, c.gameEnds = name, time.Now().Add(gameLease)
}

func (c *Controller) Work(at time.Time) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	defer func() {
		if failure := recover(); failure != nil {
			c.release(Halted, fmt.Sprint("program error: ", failure))
		}
	}()
	now, err := c.board.Read()
	if err != nil {
		c.failed++
		if c.failed >= readFailures && c.guard != nil {
			c.release(Halted, "the board stopped responding: "+err.Error())
		} else if c.guard != nil {
			for _, fan := range c.config.Fans {
				if fan.On {
					c.board.Set(fan.ID, 100)
				}
			}
			c.guard.Beat()
		}
		return
	}
	c.failed, c.now, c.at = 0, now, at
	if at.Sub(c.traced) >= traceEvery {
		c.traced = at
		if len(c.trail) >= traceKept {
			c.trail = c.trail[1:]
		}
		c.trail = append(c.trail, Trace{at.UnixMilli(), now.Temperatures, now.Duty})
	}
	if c.guard == nil {
		return
	}
	alarm := c.hottest() >= HotFull
	if c.job != nil && c.hottest() >= HotFrom {
		c.job, c.phase = nil, Driving
		c.problem = "Calibration stopped because it got too hot."
	}
	for _, fan := range c.config.Fans {
		if !fan.On && (c.job == nil || c.job.Fan != fan.ID) {
			if _, sent := c.sent[fan.ID]; sent {
				c.release(Watching, "")
				if err := c.take(); err != nil {
					c.release(Halted, err.Error())
				}
				return
			}
			continue
		}
		if c.engines[fan.ID] == nil {
			c.engines[fan.ID] = &Engine{speed: now.Duty[fan.ID]}
		}
		speed := c.engines[fan.ID].Next(fan, c.profile(), now.Temperatures, at)
		if _, known := mix(fan, now.Temperatures); !known {
			c.troubles[fan.ID] = "the sensor isn't responding, so full speed"
		} else if c.troubles[fan.ID] == "the sensor isn't responding, so full speed" {
			delete(c.troubles, fan.ID)
		}
		if c.job != nil && c.job.Fan == fan.ID {
			speed = c.jobSpeed(fan, now, at, speed)
			if c.job == nil {
				speed = c.engines[fan.ID].speed
			}
		}
		if alarm || c.stalled(fan, speed, now, at) {
			speed = 100
		}
		if !c.put(fan, speed, now) {
			return
		}
	}
	if err := c.guard.Beat(); err != nil {
		c.release(Halted, "the watchdog stopped working, and Blackbox doesn't control fans without it")
	}
}

func (c *Controller) hottest() float64 {
	return max(c.now.Temperatures["cpu"], c.now.Temperatures["gpu"])
}

func (c *Controller) put(fan Fan, speed float64, now Now) bool {
	speed = math.Round(speed)
	last, sent := c.sent[fan.ID]
	if duty, known := now.Duty[fan.ID]; sent && known && !strings.HasPrefix(fan.ID, "nvidia:") {
		if math.Abs(duty-last) > wrongDuty {
			c.fights[fan.ID]++
		} else {
			c.fights[fan.ID] = 0
		}
		if c.fights[fan.ID] >= fightLimit {
			c.release(Halted, fmt.Sprintf("%s: something else also changes the speed, such as FanControl, SIV or the BIOS. Keep only one fan program", fan.Name))
			return false
		}
	}
	if sent && last == speed && c.fights[fan.ID] == 0 {
		return true
	}
	if err := c.board.Set(fan.ID, speed); errors.Is(err, ErrFixed) {
		for i := range c.config.Fans {
			if c.config.Fans[i].ID == fan.ID {
				c.config.Fans[i].On = false
			}
		}
		c.troubles[fan.ID] = err.Error()
		return true
	} else if err != nil {
		c.release(Halted, fmt.Sprintf("%s: %v", fan.Name, err))
		return false
	}
	c.sent[fan.ID] = speed
	return true
}

const stuck = "it isn't spinning although it has power. Check the cable and blades"

func (c *Controller) stalled(fan Fan, speed float64, now Now, at time.Time) bool {
	rpm, turns := now.RPM[fan.ID]
	if !turns && fan.Calibration == nil && fan.Role != RolePump {
		return false
	}
	if c.job != nil && c.job.Fan == fan.ID || rpm > 0 || speed < fan.Least() || c.sent[fan.ID] < fan.Least() {
		delete(c.still, fan.ID)
		if rpm > 0 && c.troubles[fan.ID] == stuck {
			delete(c.troubles, fan.ID)
		}
		return false
	}
	if c.still[fan.ID].IsZero() {
		c.still[fan.ID] = at
	}
	if at.Sub(c.still[fan.ID]) < stallAfter {
		return false
	}
	if c.troubles[fan.ID] == "" {
		c.log(fan.Name + ": " + stuck)
	}
	c.troubles[fan.ID] = stuck
	return true
}

func (c *Controller) Find(id string) error { return c.begin(id, Finding) }

func (c *Controller) Calibrate(id string) error { return c.begin(id, Calibrating) }

func (c *Controller) begin(id string, phase Phase) error {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	at := slices.IndexFunc(c.config.Fans, func(fan Fan) bool { return fan.ID == id })
	switch {
	case at < 0:
		return errors.New("unknown fan")
	case c.guard == nil:
		return errors.New("turn on fan control first")
	case c.job != nil:
		return errors.New("the previous action is still running")
	case c.hottest() >= tooHot:
		return errors.New("it's too hot for this right now. Try again when the computer has cooled down")
	}
	if _, turns := c.now.RPM[id]; phase == Calibrating && !turns {
		return errors.New("this fan doesn't report its speed, so there is nothing to measure")
	}
	c.phase, c.problem = phase, ""
	c.job = &job{Job: Job{Fan: id, Phase: phase, Steps: []Step{}}, base: c.now.Duty[id]}
	return nil
}

func (c *Controller) Cancel() {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.job != nil {
		c.job, c.phase = nil, Driving
	}
}

func (c *Controller) jobSpeed(fan Fan, now Now, at time.Time, usual float64) float64 {
	job := c.job
	if job.since.IsZero() {
		job.since = at
	}
	passed := at.Sub(job.since)
	if job.Phase == Finding {
		if passed >= findTime {
			c.job, c.phase = nil, Driving
			return usual
		}
		job.Percent = int(100 * passed / findTime)
		job.Duty = 100
		if job.base > 65 {
			job.Duty = int(max(fan.Least(), 35))
			if fan.Role == RolePump {
				job.Duty = 100
			}
		}
		return float64(job.Duty)
	}

	// Calibration goes down from full speed, so it is known all the time that the fan still works.
	lowest := 0
	if fan.Role == RolePump {
		lowest = PumpFloor
	}
	const size = 10
	count := (100-lowest)/size + 1
	stopped := slices.ContainsFunc(job.Steps, func(step Step) bool { return step.RPM == 0 })
	if job.Duty == 0 && len(job.Steps) == 0 {
		job.Duty = 100
	}
	if passed < settle {
		return float64(job.Duty)
	}
	if !stopped || fan.Role == RolePump {
		job.Steps = append(job.Steps, Step{job.Duty, now.RPM[fan.ID]})
		job.Percent = min(80, 80*len(job.Steps)/count)
		if now.RPM[fan.ID] > 0 && job.Duty-size >= lowest {
			job.Duty -= size
			job.since = at
			return float64(job.Duty)
		}
		if now.RPM[fan.ID] > 0 || fan.Role == RolePump {
			return c.measured(fan, job, 0, at)
		}
		job.since = at
		job.base = float64(job.Duty)
		job.Duty += size / 2
		return float64(job.Duty)
	}
	if now.RPM[fan.ID] > 0 {
		return c.measured(fan, job, job.Duty, at)
	}
	if job.Duty >= 80 {
		c.job, c.phase = nil, Driving
		c.problem = fan.Name + ": after stopping it didn't start again even at 80%, so the calibration doesn't count."
		return 100
	}
	job.Duty += size / 2
	job.Percent = min(99, 80+job.Duty/4)
	job.since = at
	return float64(job.Duty)
}

func (c *Controller) measured(fan Fan, job *job, start int, at time.Time) float64 {
	steps := slices.Clone(job.Steps)
	slices.SortFunc(steps, func(a, b Step) int { return a.P - b.P })
	result := &Calibration{At: at, Start: start}
	for _, step := range steps {
		if step.RPM == 0 {
			result.Stall = max(result.Stall, step.P)
			continue
		}
		result.Steps = append(result.Steps, step)
		result.Most = max(result.Most, step.RPM)
	}
	c.job, c.phase = nil, Driving
	if len(result.Steps) < 2 {
		c.problem = fan.Name + ": too few measurements to conclude anything."
		return 100
	}
	if result.Start > 0 {
		result.Start = min(100, result.Start+5)
	}
	for i := range c.config.Fans {
		if c.config.Fans[i].ID == fan.ID {
			c.config.Fans[i].Calibration = result
		}
	}
	if err := c.keep(); err != nil {
		c.log("Calibration result: " + err.Error())
	}
	return max(fan.Least(), float64(result.Start))
}
