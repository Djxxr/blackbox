package cooling

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"time"
)

// Talking to the service: one connection is one question and one answer. The service checks each question anew,
// because any program on the account that turned control on may ask it.

type request struct {
	Do     string  `json:"do"`
	Fan    string  `json:"fan"`
	Game   string  `json:"game"`
	Config *Config `json:"config"`
}

type answer struct {
	Failure string  `json:"failure"`
	State   State   `json:"state"`
	Trail   []Trace `json:"trail,omitempty"`
}

const (
	mostRequest = 256 << 10
	mostAnswer  = 1 << 20
	talkLimit   = 3 * time.Second
)

func (c *Controller) answer(ask request) answer {
	var err error
	switch ask.Do {
	case "state":
	case "trail":
		return answer{State: c.State(), Trail: c.Trail()}
	case "config":
		if ask.Config == nil {
			err = errors.New("no settings")
		} else {
			err = c.Configure(*ask.Config)
		}
	case "find":
		err = c.Find(ask.Fan)
	case "calibrate":
		err = c.Calibrate(ask.Fan)
	case "cancel":
		c.Cancel()
	case "game":
		if ask.Game != "" && !gameName.MatchString(ask.Game) {
			err = errors.New("invalid game name")
		} else {
			c.Game(ask.Game)
		}
	default:
		err = errors.New("unknown command")
	}
	reply := answer{State: c.State()}
	if err != nil {
		reply.Failure = err.Error()
	}
	return reply
}

// serveOne handles one connection.
func (c *Controller) serveOne(connection io.ReadWriter) {
	line, err := bufio.NewReader(io.LimitReader(connection, mostRequest)).ReadBytes('\n')
	if err != nil {
		return
	}
	var ask request
	reply := answer{Failure: "unintelligible command"}
	if json.Unmarshal(line, &ask) == nil {
		reply = c.answer(ask)
	}
	content, err := json.Marshal(reply)
	if err != nil {
		return
	}
	connection.Write(append(content, '\n'))
}

// ErrMissing means that the control service doesn't exist or isn't running.
var ErrMissing = errors.New("fan control isn't installed")

func talk(ask request) (State, error) {
	reply, err := converse(ask)
	return reply.State, err
}

// AskTrail asks for the last minutes.
func AskTrail() ([]Trace, error) {
	reply, err := converse(request{Do: "trail"})
	return append([]Trace{}, reply.Trail...), err
}

func converse(ask request) (answer, error) {
	var reply answer
	connection, err := dial()
	if err != nil {
		return reply, err
	}
	defer connection.Close()
	content, _ := json.Marshal(ask)
	if _, err := connection.Write(append(content, '\n')); err != nil {
		return reply, err
	}
	if err := json.NewDecoder(io.LimitReader(connection, mostAnswer)).Decode(&reply); err != nil {
		return reply, errors.New("the fan control service didn't respond")
	}
	if reply.Failure != "" {
		return reply, errors.New(reply.Failure)
	}
	return reply, nil
}

// Ask asks the service for its state.
func Ask() (State, error)                   { return talk(request{Do: "state"}) }
func Send(config Config) (State, error)     { return talk(request{Do: "config", Config: &config}) }
func FindFan(id string) (State, error)      { return talk(request{Do: "find", Fan: id}) }
func CalibrateFan(id string) (State, error) { return talk(request{Do: "calibrate", Fan: id}) }
func CancelJob() (State, error)             { return talk(request{Do: "cancel"}) }
func Playing(game string) (State, error)    { return talk(request{Do: "game", Game: game}) }
