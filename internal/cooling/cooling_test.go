package cooling

import (
	"errors"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// bench is a fake computer: fans have inertia and a starting threshold, and the temperature reacts to cooling.
type bench struct {
	temps    map[string]float64
	duty     map[string]float64
	rpm      map[string]float64
	stall    map[string]float64
	stuck    map[string]bool
	bios     bool
	broken   error
	noRelese error
	foreign  bool // another program overwrites the speed
	boom     bool
	writes   int
}

func newBench() *bench {
	return &bench{temps: map[string]float64{"cpu": 40, "gpu": 35}, duty: map[string]float64{"t:cpu": 50, "t:case": 50, "t:pump": 100},
		rpm: map[string]float64{"t:cpu": 900, "t:case": 700, "t:pump": 2800}, stall: map[string]float64{"t:cpu": 12, "t:case": 22}, stuck: map[string]bool{}, bios: true}
}

func (b *bench) Name() string { return "udawana" }
func (b *bench) Channels() []Channel {
	return []Channel{{ID: "t:cpu", Name: "CPU Fan", Role: RoleCPU}, {ID: "t:case", Name: "Case", Role: RoleIntake, Graphics: true}, {ID: "t:pump", Name: "Pump", Role: RolePump}}
}
func (b *bench) Read() (Now, error) {
	if b.boom {
		panic("bum")
	}
	if b.broken != nil {
		return Now{}, b.broken
	}
	now := Now{map[string]float64{}, map[string]int{}, map[string]float64{}}
	for id, value := range b.temps {
		now.Temperatures[id] = value
	}
	for id, duty := range b.duty {
		now.Duty[id], now.RPM[id] = duty, int(b.rpm[id])
		if b.foreign {
			now.Duty[id] = 33
		}
	}
	return now, nil
}
func (b *bench) Set(id string, percent float64) error {
	b.duty[id], b.bios = percent, false
	b.writes++
	return b.broken
}
func (b *bench) Release() error {
	if b.noRelese != nil {
		return b.noRelese
	}
	b.bios = true
	return nil
}
func (b *bench) Memory() []byte { return []byte("state") }

func (b *bench) physics() {
	for id, duty := range b.duty {
		target := duty * 18
		limit := b.stall[id]
		if b.rpm[id] == 0 {
			limit *= 1.5 // starting takes more than keeping on spinning
		}
		if duty < limit || b.stuck[id] {
			target = 0
		}
		b.rpm[id] += (target - b.rpm[id]) * 0.6
		if b.rpm[id] < 60 {
			b.rpm[id] = 0
		}
	}
}

type watchman struct {
	beats  int
	dead   bool
	closed bool
}

func (w *watchman) Beat() error {
	if w.dead {
		return errors.New("dead")
	}
	w.beats++
	return nil
}
func (w *watchman) Close() { w.closed = true }

func begin(t *testing.T) (*bench, *Controller, *watchman, func(seconds int)) {
	t.Helper()
	board, guard := newBench(), &watchman{}
	c := NewController(board, Config{Profile: Normal})
	c.Guard = func(memory []byte) (Guarding, error) {
		if string(memory) != "state" || board.writes > 0 && !board.bios {
			t.Error("the guard started after the first write")
		}
		return guard, nil
	}
	clock := time.Unix(1_800_000_000, 0)
	run := func(seconds int) {
		for range seconds {
			clock = clock.Add(Tick)
			board.physics()
			c.Work(clock)
		}
	}
	return board, c, guard, run
}

func enable(t *testing.T, c *Controller, change func(*Config)) {
	t.Helper()
	config := c.State().Config
	config.On = true
	fans := append([]Fan{}, config.Fans...)
	for i := range fans {
		fans[i].On = true
	}
	config.Fans = fans
	if change != nil {
		change(&config)
	}
	if err := c.Configure(config); err != nil {
		t.Fatal(err)
	}
}

func TestNothingIsWrittenBeforeEnable(t *testing.T) {
	board, c, _, run := begin(t)
	board.temps["cpu"] = 99
	run(100)
	if c.Find("t:cpu") == nil || c.Calibrate("t:cpu") == nil {
		t.Error("it started without being enabled")
	}
	if board.writes != 0 {
		t.Error("a write without approval")
	}
}

func TestLimitsHoldInEveryProfile(t *testing.T) {
	board, c, _, run := begin(t)
	enable(t, c, func(config *Config) {
		for i := range config.Fans { // the worst curves that can be drawn
			for _, profile := range Profiles {
				config.Fans[i].Curves[profile] = []Point{{20, 0}, {110, 0}}
			}
		}
	})
	for degrees := 30.0; degrees < 100; degrees += 1 {
		board.temps["cpu"] = degrees
		run(20)
		if board.duty["t:pump"] < PumpFloor {
			t.Fatalf("pump %v%% at %v°C", board.duty["t:pump"], degrees)
		}
		if board.duty["t:cpu"] < CPUFloor {
			t.Fatalf("CPU %v%% at %v°C", board.duty["t:cpu"], degrees)
		}
		if floor := Floor(degrees); board.duty["t:cpu"] < floor-8 {
			t.Fatalf("too slow: %v%% at %v°C, minimum %v", board.duty["t:cpu"], degrees, floor)
		}
	}
	if board.duty["t:case"] != 100 {
		t.Error("hot, and the case fan isn't at full speed")
	}
}

func TestOneHotReadingIsEnoughForFullSpeed(t *testing.T) {
	board, c, _, run := begin(t)
	enable(t, c, nil)
	run(30)
	board.temps["gpu"] = 91 // the CPU is cool, and the CPU fan starts anyway
	run(1)
	if board.duty["t:cpu"] != 100 || board.duty["t:case"] != 100 {
		t.Error(board.duty)
	}
}

func TestLostSensorMeansFullSpeed(t *testing.T) {
	board, c, _, run := begin(t)
	enable(t, c, nil)
	run(30)
	delete(board.temps, "gpu")
	run(1)
	if board.duty["t:case"] != 100 {
		t.Error("a fan without a sensor slowed down", board.duty)
	}
	if board.duty["t:cpu"] == 100 {
		t.Error("the GPU sensor doesn't concern the CPU fan")
	}
	board.temps["gpu"] = math.NaN()
	run(1)
	if board.duty["t:case"] != 100 {
		t.Error("NaN passed as a temperature")
	}
	board.temps["gpu"] = 35
	run(60)
	if board.duty["t:case"] > 70 {
		t.Error("still howling after the sensor came back", board.duty)
	}
}

func TestEveryFailureEndsInBIOS(t *testing.T) {
	for name, fail := range map[string]func(*bench, *Controller, *watchman){
		"silent board":    func(b *bench, _ *Controller, _ *watchman) { b.broken = errors.New("silence") },
		"program error":   func(b *bench, _ *Controller, _ *watchman) { b.boom = true },
		"dead guard":      func(_ *bench, _ *Controller, w *watchman) { w.dead = true },
		"another program": func(b *bench, _ *Controller, _ *watchman) { b.foreign = true },
		"closing":         func(_ *bench, c *Controller, _ *watchman) { c.Close() },
		"sleep":           func(_ *bench, c *Controller, _ *watchman) { c.Sleep() },
		"user turns it off": func(_ *bench, c *Controller, _ *watchman) {
			config := c.State().Config
			config.On = false
			c.Configure(config)
		},
	} {
		board, c, guard, run := begin(t)
		enable(t, c, nil)
		run(20)
		if board.bios {
			t.Fatal("control wasn't taken")
		}
		fail(board, c, guard)
		run(12)
		if !board.bios {
			t.Error(name, "control stayed in the program")
		}
		if !guard.closed {
			t.Error(name, "the guard was left alone")
		}
		writes := board.writes
		board.broken, board.boom, board.foreign = nil, false, false
		run(20)
		if board.writes != writes {
			t.Error(name, "the program went back to controlling by itself")
		}
	}
}

func TestSleepAndWake(t *testing.T) {
	board, c, _, run := begin(t)
	enable(t, c, nil)
	run(5)
	c.Sleep()
	run(3)
	if !board.bios || c.State().Phase != Asleep {
		t.Fatal("fell asleep while in control")
	}
	c.Wake()
	run(2)
	if board.bios || c.State().Phase != Driving {
		t.Error("didn't come back after waking up")
	}
}

func TestFailedReleaseLeavesTheGuard(t *testing.T) {
	board, c, guard, run := begin(t)
	enable(t, c, nil)
	run(5)
	board.noRelese = errors.New("impossible")
	c.Close()
	beats := guard.beats
	run(10)
	if guard.closed || guard.beats != beats {
		t.Error("the guard has to stay and hear the silence")
	}
}

func TestStuckFanIsNoticed(t *testing.T) {
	board, c, _, run := begin(t)
	enable(t, c, nil)
	run(20)
	board.stuck["t:cpu"] = true
	run(20)
	if state := c.State(); board.duty["t:cpu"] != 100 || !strings.Contains(state.Live[0].Problem, "isn't spinning") {
		t.Errorf("%v %+v", board.duty, state.Live[0])
	}
	board.stuck["t:cpu"] = false
	run(60)
	if state := c.State(); state.Live[0].Problem != "" || board.duty["t:cpu"] == 100 {
		t.Errorf("%v %+v", board.duty, state.Live[0])
	}
}

func TestCalibration(t *testing.T) {
	board, c, _, run := begin(t)
	enable(t, c, nil)
	run(10)
	if err := c.Calibrate("t:case"); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		run(1)
		if board.duty["t:cpu"] < CPUFloor || board.duty["t:pump"] < PumpFloor {
			t.Fatal("calibrating one moved others")
		}
		if c.State().Job == nil {
			break
		}
	}
	result := c.State().Config.Fans[1].Calibration
	if result == nil || result.Stall != 20 || result.Start < 35 || result.Start > 45 || result.Most < 1700 {
		t.Fatalf("%+v %s", result, c.State().Problem)
	}

	if err := c.Calibrate("t:pump"); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		run(1)
		if board.duty["t:pump"] < PumpFloor {
			t.Fatal("the pump went below its minimum", board.duty["t:pump"])
		}
	}
	if pump := c.State().Config.Fans[2].Calibration; pump == nil || pump.Stall != 0 || pump.Start != 0 {
		t.Errorf("%+v", pump)
	}

	c.Calibrate("t:cpu")
	run(10)
	board.temps["cpu"] = 82
	run(1)
	if state := c.State(); state.Job != nil || state.Problem == "" || state.Phase != Driving {
		t.Errorf("%+v", state)
	}
}

func TestFindEndsByItself(t *testing.T) {
	board, c, _, run := begin(t)
	enable(t, c, nil)
	run(20)
	before := board.duty["t:case"]
	c.Find("t:case")
	run(2)
	if board.duty["t:case"] == before {
		t.Error("nothing can be heard")
	}
	run(60)
	if state := c.State(); state.Job != nil || math.Abs(board.duty["t:case"]-before) > 3 {
		t.Error("didn't go back to the curve", board.duty, before)
	}
}

func TestSpeedDoesNotJump(t *testing.T) {
	fan := Fresh(Channel{ID: "t:cpu", Role: RoleCPU})
	var engine Engine
	at := time.Unix(1_800_000_000, 0)
	last, turns, direction := 0.0, 0, 0
	for i := range 3600 {
		at = at.Add(time.Second)
		degrees := 55 + 9*rand.Float64()*float64(i%3) // a jumpy reading, like on a Ryzen
		speed := engine.Next(fan, Normal, map[string]float64{"cpu": degrees}, at)
		if i > 60 {
			if math.Abs(speed-last) > rampUp {
				t.Fatalf("a jump from %v to %v", last, speed)
			}
			if next := int(math.Copysign(1, speed-last)); math.Abs(speed-last) > 1 && next != direction {
				turns, direction = turns+1, next
			}
		}
		last = speed
	}
	if turns > 40 {
		t.Errorf("changed direction %d times in an hour", turns)
	}
}

func TestConfigIsChecked(t *testing.T) {
	good := func() Config {
		return Config{Profile: Normal, Fans: []Fan{Fresh(Channel{ID: "ite:0", Name: "CPU", Role: RoleCPU})}, Games: map[string]Profile{"game.exe": Gaming}}
	}
	if err := good().Check(); err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func(*Config){
		"profile":   func(c *Config) { c.Profile = "turbo" },
		"id":        func(c *Config) { c.Fans[0].ID = "../x" },
		"twice":     func(c *Config) { c.Fans = append(c.Fans, c.Fans[0]) },
		"role":      func(c *Config) { c.Fans[0].Role = "x" },
		"stop CPU":  func(c *Config) { c.Fans[0].MayStop = true },
		"no sensor": func(c *Config) { c.Fans[0].Sources = nil },
		"sensor":    func(c *Config) { c.Fans[0].Sources = []string{"C:\\x"} },
		"falls":     func(c *Config) { c.Fans[0].Curves[Normal] = []Point{{30, 80}, {60, 40}} },
		"NaN":       func(c *Config) { c.Fans[0].Curves[Normal] = []Point{{30, math.NaN()}, {60, 40}} },
		"back":      func(c *Config) { c.Fans[0].Curves[Normal] = []Point{{60, 20}, {30, 40}} },
		"no curve":  func(c *Config) { delete(c.Fans[0].Curves, Gaming) },
		"game":      func(c *Config) { c.Games = map[string]Profile{"a/b": Gaming} },
	} {
		config := good()
		if spoil(&config); config.Check() == nil {
			t.Error(name)
		}
	}
	for _, role := range roles {
		for _, calm := range []float64{0, 0.3, 0.5, 1} {
			fan := Fresh(Channel{ID: "t:a", Role: role})
			fan.Curves[Normal] = Usual(role, calm)
			if err := fan.check(); err != nil {
				t.Error(role, calm, err)
			}
		}
	}
}

func TestGameProfileIsOnlyBorrowed(t *testing.T) {
	_, c, _, run := begin(t)
	enable(t, c, func(config *Config) { config.Games = map[string]Profile{"game.exe": Gaming} })
	c.Game("game.exe")
	run(1)
	if state := c.State(); state.Profile != Gaming || state.Game != "game.exe" {
		t.Errorf("%+v", state.Profile)
	}
	c.gameEnds = time.Now().Add(-time.Second)
	if c.State().Profile != Normal {
		t.Error("the game's profile stayed forever")
	}
}

func TestReplayCountsWhatIsHeard(t *testing.T) {
	fan := Fresh(Channel{ID: "t:cpu", Role: RoleCPU})
	at := time.Unix(1_800_000_000, 0)
	var samples []Sample
	for i := range 720 { // two hours, with a short load every 10 minutes
		degrees := 42.0
		if i%60 < 18 {
			degrees = 74
		}
		samples = append(samples, Sample{at.Add(time.Duration(i) * 10 * time.Second), map[string]float64{"cpu": degrees}})
	}
	usual := Replay(fan, Normal, samples)
	fan.Curves[Normal] = []Point{{0, 60}, {110, 60}}
	flat := Replay(fan, Normal, samples)
	if usual.Changes < 9 || usual.Changes > 13 || flat.Changes != 0 || math.Abs(flat.Average-60) > 0.5 || math.Abs(usual.Hours-2) > 0.1 {
		t.Errorf("ordinary %+v, flat %v %v", usual.Changes, flat.Changes, flat.Average)
	}
	if len(usual.Line) > 2*lineDots {
		t.Error("too many points for the chart")
	}
	if empty := Replay(fan, Normal, nil); empty.Line == nil || empty.Hours != 0 {
		t.Error("no recordings isn't zero changes")
	}
}

// strange is a board with a known chip on which nobody has confirmed control yet.
type strange struct{ *bench }

func (strange) Untested() bool { return true }

func TestUntestedBoardNeedsASeparateApproval(t *testing.T) {
	b := newBench()
	c := NewController(strange{b}, Config{Profile: Normal})
	c.Guard = func([]byte) (Guarding, error) { return &watchman{}, nil }
	c.Work(time.Now())
	if !c.State().Untested {
		t.Fatal("the window doesn't know")
	}
	config := c.State().Config
	config.On = true
	if c.Configure(config) == nil || !b.bios {
		t.Error("control started without the approval")
	}
	config.Trial = true
	if err := c.Configure(config); err != nil {
		t.Error(err)
	}
}
