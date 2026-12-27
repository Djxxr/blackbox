package cooling

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"time"
)

// Rozmowa z usługą: jedno połączenie to jedno pytanie i jedna odpowiedź. Usługa sprawdza każde pytanie od nowa,
// bo może je zadać dowolny program z konta, które włączyło sterowanie.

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
			err = errors.New("brak ustawień")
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
			err = errors.New("zła nazwa gry")
		} else {
			c.Game(ask.Game)
		}
	default:
		err = errors.New("nieznane polecenie")
	}
	reply := answer{State: c.State()}
	if err != nil {
		reply.Failure = err.Error()
	}
	return reply
}

// serveOne obsługuje jedno połączenie.
func (c *Controller) serveOne(connection io.ReadWriter) {
	line, err := bufio.NewReader(io.LimitReader(connection, mostRequest)).ReadBytes('\n')
	if err != nil {
		return
	}
	var ask request
	reply := answer{Failure: "niezrozumiałe polecenie"}
	if json.Unmarshal(line, &ask) == nil {
		reply = c.answer(ask)
	}
	content, err := json.Marshal(reply)
	if err != nil {
		return
	}
	connection.Write(append(content, '\n'))
}

// ErrMissing znaczy, że usługi sterowania nie ma albo nie działa.
var ErrMissing = errors.New("sterowanie nie jest zainstalowane")

func talk(ask request) (State, error) {
	reply, err := converse(ask)
	return reply.State, err
}

// AskTrail pyta o ostatnie minuty.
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
		return reply, errors.New("usługa sterowania nie odpowiedziała")
	}
	if reply.Failure != "" {
		return reply, errors.New(reply.Failure)
	}
	return reply, nil
}

// Ask pyta usługę o stan.
func Ask() (State, error)                   { return talk(request{Do: "state"}) }
func Send(config Config) (State, error)     { return talk(request{Do: "config", Config: &config}) }
func FindFan(id string) (State, error)      { return talk(request{Do: "find", Fan: id}) }
func CalibrateFan(id string) (State, error) { return talk(request{Do: "calibrate", Fan: id}) }
func CancelJob() (State, error)             { return talk(request{Do: "cancel"}) }
func Playing(game string) (State, error)    { return talk(request{Do: "game", Game: game}) }
