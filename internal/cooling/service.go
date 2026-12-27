package cooling

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Commands with which Blackbox starts itself.
const (
	CommandInstall = "cooling-install"
	CommandRemove  = "cooling-remove"
	CommandService = "cooling-service"

	configName = "cooling.json"
	firstPause = 5 * time.Second // right after the system starts, drivers are only getting up
	calmTime   = time.Minute     // this much calm work means that control doesn't hang the computer
	wakePause  = 4 * time.Second
	boardAgain = 30 * time.Second
)

// Known says whether this is a command of a process with administrator rights.
func Known(command string) bool { return command == CommandInstall || command == CommandRemove }

func loadConfig(directory string) Config {
	config := Config{Profile: Normal}
	content, err := os.ReadFile(filepath.Join(directory, configName))
	if err == nil && json.Unmarshal(content, &config) == nil && config.Check() == nil {
		return config
	}
	return Config{Profile: Normal}
}

func saveConfig(directory string, config Config) error {
	content, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(directory, configName)
	if err := os.WriteFile(path+".new", content, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// host is what differs between systems.
type host struct {
	directory  string // only the administrator writes here
	program    string
	listen     func(serve func(connection readWriter)) (func(), error)
	mark       func(on bool) // a trace that control is on; it survives a sudden power-off
	marked     bool          // the trace was left last time
	log        func(string)
	controller chan *Controller
}

type readWriter interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
}

// serve runs the service until `stop` is closed.
func (h *host) serve(version string, stop <-chan struct{}) error {
	pause := func(length time.Duration) bool {
		select {
		case <-stop:
			return false
		case <-time.After(length):
			return true
		}
	}
	if !pause(firstPause) {
		return nil
	}
	board, err := openBoard()
	for err != nil { // the driver may not be up yet
		h.log(err.Error())
		if errors.Is(err, errNever) || !pause(boardAgain) {
			return err
		}
		board, err = openBoard()
	}
	config := loadConfig(h.directory)
	wanted := config.On
	config.On = false // taking control always goes the same way as clicking Enable
	controller := NewController(board, config)
	controller.Version, controller.Log = version, h.log
	controller.Keep = func(config Config) error { return saveConfig(h.directory, config) }
	controller.Guard = func(memory []byte) (Guarding, error) {
		h.mark(true)
		return StartGuard(exec.Command(h.program, CommandGuard), memory)
	}
	defer func() {
		controller.Close()
		h.mark(false)
	}()
	h.controller <- controller

	if wanted && h.marked {
		controller.Stand("Last time the computer turned off within the first minute of fan control, so the BIOS controls the fans. Turn it on again if that was a coincidence.")
	} else if wanted {
		config = controller.State().Config
		config.On = true
		if err := controller.Configure(config); err != nil {
			controller.Stand(err.Error())
		}
	}
	closeListener, err := h.listen(func(connection readWriter) { controller.serveOne(connection) })
	if err != nil {
		return err
	}
	defer closeListener()

	ticker := time.NewTicker(Tick)
	defer ticker.Stop()
	var driving time.Time
	for {
		select {
		case <-stop:
			return nil
		case at := <-ticker.C:
			controller.Work(at)
			switch phase := controller.State().Phase; {
			case phase == Watching || phase == Halted || phase == Asleep:
				if !driving.IsZero() {
					driving = time.Time{}
					h.mark(false)
				}
			case driving.IsZero():
				driving = at
			case at.Sub(driving) > calmTime && at.Sub(driving) < calmTime+2*Tick:
				h.mark(false)
			}
		}
	}
}

// Stand leaves control to the BIOS and says why. The user's settings don't change.
func (c *Controller) Stand(problem string) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.phase, c.problem = Halted, problem
}

// errNever means that waiting won't help.
var errNever = errors.New("this hardware isn't supported")
