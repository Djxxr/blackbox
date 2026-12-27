package cooling

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Komendy, z którymi Blackbox uruchamia sam siebie.
const (
	CommandInstall = "cooling-install"
	CommandRemove  = "cooling-remove"
	CommandService = "cooling-service"

	configName = "cooling.json"
	firstPause = 5 * time.Second // zaraz po starcie systemu sterowniki dopiero wstają
	calmTime   = time.Minute     // tyle spokojnej pracy znaczy, że sterowanie nie wiesza komputera
	wakePause  = 4 * time.Second
	boardAgain = 30 * time.Second
)

// Known mówi, czy to komenda procesu z prawami administratora.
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

// host to rzeczy, które różnią się między systemami.
type host struct {
	directory  string // zapisuje tu tylko administrator
	program    string
	listen     func(serve func(connection readWriter)) (func(), error)
	mark       func(on bool) // ślad, że sterowanie trwa; przeżywa nagłe wyłączenie
	marked     bool          // poprzednim razem ślad został
	log        func(string)
	controller chan *Controller
}

type readWriter interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
}

// serve prowadzi usługę aż do zamknięcia `stop`.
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
	for err != nil { // sterownik mógł jeszcze nie wstać
		h.log(err.Error())
		if errors.Is(err, errNever) || !pause(boardAgain) {
			return err
		}
		board, err = openBoard()
	}
	config := loadConfig(h.directory)
	wanted := config.On
	config.On = false // przejęcie sterowania idzie zawsze tą samą drogą co kliknięcie Enable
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
		controller.Stand("Poprzednim razem komputer wyłączył się w pierwszej minucie sterowania, więc wentylatorami rządzi BIOS. Włącz je jeszcze raz, jeśli to był przypadek.")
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

// Stand zostawia sterowanie BIOS-owi i mówi dlaczego. Ustawienia użytkownika się nie zmieniają.
func (c *Controller) Stand(problem string) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.phase, c.problem = Halted, problem
}

// errNever znaczy, że czekanie nic nie da.
var errNever = errors.New("ten sprzęt nie jest obsługiwany")
