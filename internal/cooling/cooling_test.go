package cooling

import (
	"errors"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// bench to udawany komputer: wentylatory mają bezwładność i próg ruszenia, a temperatura reaguje na chłodzenie.
type bench struct {
	temps    map[string]float64
	duty     map[string]float64
	rpm      map[string]float64
	stall    map[string]float64
	stuck    map[string]bool
	bios     bool
	broken   error
	noRelese error
	foreign  bool // inny program nadpisuje prędkość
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
func (b *bench) Memory() []byte { return []byte("stan") }

func (b *bench) physics() {
	for id, duty := range b.duty {
		target := duty * 18
		limit := b.stall[id]
		if b.rpm[id] == 0 {
			limit *= 1.5 // żeby ruszyć, trzeba więcej niż żeby się kręcić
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
		return errors.New("nie żyje")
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
		if string(memory) != "stan" || board.writes > 0 && !board.bios {
			t.Error("strażnik wystartował po pierwszym zapisie")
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
		t.Error("ruszyło bez włączenia")
	}
	if board.writes != 0 {
		t.Error("zapis bez zgody")
	}
}

func TestLimitsHoldInEveryProfile(t *testing.T) {
	board, c, _, run := begin(t)
	enable(t, c, func(config *Config) {
		for i := range config.Fans { // najgorsze krzywe, jakie da się narysować
			for _, profile := range Profiles {
				config.Fans[i].Curves[profile] = []Point{{20, 0}, {110, 0}}
			}
		}
	})
	for degrees := 30.0; degrees < 100; degrees += 1 {
		board.temps["cpu"] = degrees
		run(20)
		if board.duty["t:pump"] < PumpFloor {
			t.Fatalf("pompa %v%% przy %v°C", board.duty["t:pump"], degrees)
		}
		if board.duty["t:cpu"] < CPUFloor {
			t.Fatalf("CPU %v%% przy %v°C", board.duty["t:cpu"], degrees)
		}
		if floor := Floor(degrees); board.duty["t:cpu"] < floor-8 {
			t.Fatalf("za wolno: %v%% przy %v°C, minimum %v", board.duty["t:cpu"], degrees, floor)
		}
	}
	if board.duty["t:case"] != 100 {
		t.Error("gorąco, a obudowa nie na pełnej")
	}
}

func TestOneHotReadingIsEnoughForFullSpeed(t *testing.T) {
	board, c, _, run := begin(t)
	enable(t, c, nil)
	run(30)
	board.temps["gpu"] = 91 // CPU jest chłodny, a wentylator CPU i tak rusza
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
		t.Error("wentylator bez czujnika zwolnił", board.duty)
	}
	if board.duty["t:cpu"] == 100 {
		t.Error("czujnik GPU nie dotyczy wentylatora CPU")
	}
	board.temps["gpu"] = math.NaN()
	run(1)
	if board.duty["t:case"] != 100 {
		t.Error("NaN przeszedł jako temperatura")
	}
	board.temps["gpu"] = 35
	run(60)
	if board.duty["t:case"] > 70 {
		t.Error("po powrocie czujnika dalej wyje", board.duty)
	}
}

func TestEveryFailureEndsInBIOS(t *testing.T) {
	for name, fail := range map[string]func(*bench, *Controller, *watchman){
		"płyta milczy":    func(b *bench, _ *Controller, _ *watchman) { b.broken = errors.New("silence") },
		"błąd programu":   func(b *bench, _ *Controller, _ *watchman) { b.boom = true },
		"martwy strażnik": func(_ *bench, _ *Controller, w *watchman) { w.dead = true },
		"inny program":    func(b *bench, _ *Controller, _ *watchman) { b.foreign = true },
		"zamknięcie":      func(_ *bench, c *Controller, _ *watchman) { c.Close() },
		"uśpienie":        func(_ *bench, c *Controller, _ *watchman) { c.Sleep() },
		"użytkownik wyłącza": func(_ *bench, c *Controller, _ *watchman) {
			config := c.State().Config
			config.On = false
			c.Configure(config)
		},
	} {
		board, c, guard, run := begin(t)
		enable(t, c, nil)
		run(20)
		if board.bios {
			t.Fatal("nie przejęło sterowania")
		}
		fail(board, c, guard)
		run(12)
		if !board.bios {
			t.Error(name, "sterowanie zostało w programie")
		}
		if !guard.closed {
			t.Error(name, "strażnik został sam")
		}
		writes := board.writes
		board.broken, board.boom, board.foreign = nil, false, false
		run(20)
		if board.writes != writes {
			t.Error(name, "program sam wrócił do sterowania")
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
		t.Fatal("usnęło ze sterowaniem")
	}
	c.Wake()
	run(2)
	if board.bios || c.State().Phase != Driving {
		t.Error("nie wróciło po wybudzeniu")
	}
}

func TestFailedReleaseLeavesTheGuard(t *testing.T) {
	board, c, guard, run := begin(t)
	enable(t, c, nil)
	run(5)
	board.noRelese = errors.New("nie da się")
	c.Close()
	beats := guard.beats
	run(10)
	if guard.closed || guard.beats != beats {
		t.Error("strażnik ma zostać and usłyszeć ciszę")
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
			t.Fatal("kalibracja jednego ruszyła inne")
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
			t.Fatal("pompa zeszła poniżej minimum", board.duty["t:pump"])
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
		t.Error("nic nie słychać")
	}
	run(60)
	if state := c.State(); state.Job != nil || math.Abs(board.duty["t:case"]-before) > 3 {
		t.Error("nie wróciło do krzywej", board.duty, before)
	}
}

func TestSpeedDoesNotJump(t *testing.T) {
	fan := Fresh(Channel{ID: "t:cpu", Role: RoleCPU})
	var engine Engine
	at := time.Unix(1_800_000_000, 0)
	last, turns, direction := 0.0, 0, 0
	for i := range 3600 {
		at = at.Add(time.Second)
		degrees := 55 + 9*rand.Float64()*float64(i%3) // szarpany odczyt, jak na Ryzenie
		speed := engine.Next(fan, Normal, map[string]float64{"cpu": degrees}, at)
		if i > 60 {
			if math.Abs(speed-last) > rampUp {
				t.Fatalf("skok of %v na %v", last, speed)
			}
			if next := int(math.Copysign(1, speed-last)); math.Abs(speed-last) > 1 && next != direction {
				turns, direction = turns+1, next
			}
		}
		last = speed
	}
	if turns > 40 {
		t.Errorf("in godzinę zmienił kierunek %d times", turns)
	}
}

func TestConfigIsChecked(t *testing.T) {
	good := func() Config {
		return Config{Profile: Normal, Fans: []Fan{Fresh(Channel{ID: "ite:0", Name: "CPU", Role: RoleCPU})}, Games: map[string]Profile{"gra.exe": Gaming}}
	}
	if err := good().Check(); err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func(*Config){
		"profil":       func(c *Config) { c.Profile = "turbo" },
		"id":           func(c *Config) { c.Fans[0].ID = "../x" },
		"dwa times":    func(c *Config) { c.Fans = append(c.Fans, c.Fans[0]) },
		"rola":         func(c *Config) { c.Fans[0].Role = "x" },
		"stop CPU":     func(c *Config) { c.Fans[0].MayStop = true },
		"bez czujnika": func(c *Config) { c.Fans[0].Sources = nil },
		"sensor":       func(c *Config) { c.Fans[0].Sources = []string{"C:\\x"} },
		"opada":        func(c *Config) { c.Fans[0].Curves[Normal] = []Point{{30, 80}, {60, 40}} },
		"NaN":          func(c *Config) { c.Fans[0].Curves[Normal] = []Point{{30, math.NaN()}, {60, 40}} },
		"back":         func(c *Config) { c.Fans[0].Curves[Normal] = []Point{{60, 20}, {30, 40}} },
		"brak krzywej": func(c *Config) { delete(c.Fans[0].Curves, Gaming) },
		"game":         func(c *Config) { c.Games = map[string]Profile{"a/b": Gaming} },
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
	enable(t, c, func(config *Config) { config.Games = map[string]Profile{"gra.exe": Gaming} })
	c.Game("gra.exe")
	run(1)
	if state := c.State(); state.Profile != Gaming || state.Game != "gra.exe" {
		t.Errorf("%+v", state.Profile)
	}
	c.gameEnds = time.Now().Add(-time.Second)
	if c.State().Profile != Normal {
		t.Error("profil gry został na zawsze")
	}
}

func TestReplayCountsWhatIsHeard(t *testing.T) {
	fan := Fresh(Channel{ID: "t:cpu", Role: RoleCPU})
	at := time.Unix(1_800_000_000, 0)
	var samples []Sample
	for i := range 720 { // dwie godziny, co 10 minut krótkie obciążenie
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
		t.Errorf("zwykła %+v, płaska %v %v", usual.Changes, flat.Changes, flat.Average)
	}
	if len(usual.Line) > 2*lineDots {
		t.Error("za dużo punktów na wykres")
	}
	if empty := Replay(fan, Normal, nil); empty.Line == nil || empty.Hours != 0 {
		t.Error("brak nagrań to nie zero zmian")
	}
}
