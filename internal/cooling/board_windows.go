package cooling

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"blackbox/internal/graphics"
	"blackbox/internal/helper"
	"blackbox/internal/pawn"
	"blackbox/internal/probe"
	"blackbox/internal/sensors"
)

const (
	itePrefix     = "ite:"
	nuvotonPrefix = "nct:"
	cardID        = "nvidia:0"
)

// machine is the board through PawnIO and an NVIDIA card through its own driver. One of them is enough.
type machine struct {
	name     string
	driver   *pawn.Driver
	probe    *probe.Probe
	drive    *probe.Drive
	prefix   string
	card     *graphics.Reader
	least    int
	fixed    bool // the card refused, so we don't ask it again
	touched  bool // the card got a speed from us
	channels []Channel
	names    map[string]string // name of the RPM reading → header
}

// openBoard recognizes the hardware. It changes nothing in it.
func openBoard() (Board, error) {
	identity := helper.Identify()
	m := &machine{name: strings.TrimSpace(identity.Maker + " " + identity.Board), names: map[string]string{}}
	driver, err := pawn.Open(identity.Vendor)
	if err != nil {
		return nil, err
	}
	m.driver, m.probe = driver, probe.New(driver, identity)
	m.probe.Read(time.Now())
	card := graphics.NewReader()
	_, hasCard := card.Read(true)
	drive, failure := m.probe.Drive()
	if failure == nil {
		m.drive, m.prefix = drive, itePrefix
		if drive.Untested() {
			m.prefix = nuvotonPrefix
		}
		for _, output := range drive.Outputs() {
			id := m.prefix + strconv.Itoa(output.Index)
			m.channels = append(m.channels, Channel{ID: id, Name: output.Name, Role: guess(output.Name), Graphics: hasCard})
			m.names[output.Name] = id
		}
	}
	m.card = card
	if card.Fans() > 0 {
		m.least, _ = card.FanLimits()
		m.channels = append(m.channels, Channel{ID: cardID, Name: "GPU Fan", Role: RoleGPU, Graphics: true})
	}
	if len(m.channels) == 0 {
		driver.Close()
		return nil, failure
	}
	return m, nil
}

// Untested says that nobody has confirmed control on a board like this yet.
func (m *machine) Untested() bool { return m.drive != nil && m.drive.Untested() }

func (m *machine) Name() string        { return m.name }
func (m *machine) Channels() []Channel { return m.channels }

func (m *machine) Read() (Now, error) {
	readings := m.probe.Read(time.Now())
	now := Now{RPM: map[string]int{}, Duty: map[string]float64{}}
	if m.drive != nil {
		if m.probe.Chip() == "" {
			return now, errors.New("the sensor chip isn't responding")
		}
		duty, err := m.drive.Duty()
		if err != nil {
			return now, err
		}
		for _, output := range m.drive.Outputs() {
			id := m.prefix + strconv.Itoa(output.Index)
			now.RPM[id] = 0 // an empty header and a stopped fan look the same
			if value, known := duty[output.Index]; known {
				now.Duty[id] = value
			}
		}
		for _, reading := range readings {
			if id, known := m.names[reading.Name]; known && reading.Kind == sensors.Fan {
				now.RPM[id] = int(reading.Value)
			}
		}
	}
	// The main card and the one with a controlled fan are almost always the same. When they aren't, the warmer one counts.
	heat := func(state graphics.State, ok bool) bool {
		if ok && state.Temperature > 0 {
			readings = append(readings, sensors.Reading{Kind: sensors.Temperature, Part: sensors.GPU, Name: "GPU", Value: state.Temperature})
			return true
		}
		return false
	}
	if state, ok := m.card.Driven(); heat(state, ok) && m.card.Fans() > 0 {
		if state.FanPercent {
			now.Duty[cardID] = state.Fan
		} else {
			now.RPM[cardID] = int(state.Fan)
		}
	}
	if !m.card.Main() {
		heat(m.card.Read(true))
	}
	now.Temperatures = Temperatures(readings)
	return now, nil
}

func (m *machine) Set(id string, percent float64) error {
	if id == cardID {
		if m.fixed {
			return ErrFixed
		}
		if percent > 0 || m.least > 0 {
			percent = max(percent, float64(m.least))
		}
		m.touched = true
		err := m.card.SetFan(int(percent + 0.5))
		if errors.Is(err, graphics.ErrFixed) {
			m.fixed = true
			return ErrFixed
		}
		return err
	}
	index, err := strconv.Atoi(strings.TrimPrefix(id, m.prefix))
	if err != nil || m.drive == nil {
		return errors.New("unknown header")
	}
	return m.drive.Set(index, percent)
}

func (m *machine) Release() error {
	var errs []error
	if m.touched {
		errs = append(errs, m.card.ReleaseFan())
	}
	if m.drive != nil {
		errs = append(errs, m.drive.Release())
	}
	return errors.Join(errs...)
}

type memory struct {
	Board []byte `json:"board"`
	Card  bool   `json:"card"`
}

func (m *machine) Memory() []byte {
	state := memory{Card: m.card.Fans() > 0}
	if m.drive != nil {
		state.Board = m.drive.Origin()
	}
	content, _ := json.Marshal(state)
	return content
}

// prepareRestore runs in the guard: it opens its own connection right away, because after a crash it might not succeed any more.
func prepareRestore(content []byte) (func() error, error) {
	var state memory
	if err := json.Unmarshal(content, &state); err != nil {
		return nil, err
	}
	identity := helper.Identify()
	var reader *probe.Probe
	if state.Board != nil {
		driver, err := pawn.Open(identity.Vendor)
		if err != nil {
			return nil, err
		}
		reader = probe.New(driver, identity)
		reader.Read(time.Now())
		if reader.Chip() == "" {
			return nil, errors.New("the sensor chip isn't responding")
		}
	}
	var card *graphics.Reader
	if state.Card {
		card = graphics.NewReader()
	}
	return func() error {
		var errs []error
		if reader != nil {
			errs = append(errs, reader.Restore(state.Board))
		}
		if card != nil {
			errs = append(errs, card.ReleaseFan())
		}
		return errors.Join(errs...)
	}, nil
}
