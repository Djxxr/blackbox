// Package phone reads an Android phone connected with a cable: crashes of apps, the battery and free space.
//
// It uses adb, the tool from Google that every Android phone knows. Nothing is installed on the phone and nothing is changed there:
// the list of questions below is closed and all of them only read. What the phone answers stays in memory and is never saved.
package phone

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"blackbox/internal/run"
)

const (
	mostAnswer = 8 << 20
	oneLimit   = 25 * time.Second
	serverPort = "127.0.0.1:5037"
)

// questions is everything that is ever sent to a phone.
var questions = map[string][]string{
	"properties": {"getprop"},
	"battery":    {"dumpsys", "battery"},
	"capacity":   {"dumpsys", "batterystats", "--charged"},
	"heat":       {"dumpsys", "thermalservice"},
	"space":      {"df", "-k", "/data"},
	"uptime":     {"cat", "/proc/uptime"},
	"exits":      {"dumpsys", "activity", "exit-info"},
	"crashes":    {"dumpsys", "dropbox", "--print", "data_app_crash"},
	"natives":    {"dumpsys", "dropbox", "--print", "data_app_native_crash"},
	"stuck":      {"dumpsys", "dropbox", "--print", "data_app_anr"},
	"system":     {"dumpsys", "dropbox", "--print", "system_server_crash"},
}

// Phone is a device adb can see.
type Phone struct {
	Serial string `json:"serial"`
	State  string `json:"state"` // "ready", "ask", "blocked" or "offline"
	Model  string `json:"model"`
}

var serialShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)

// Find returns the path to adb, or empty text when it isn't here.
func Find() string {
	if path, err := exec.LookPath("adb"); err == nil {
		return path
	}
	for _, path := range places() {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

// Reader asks phones one at a time.
type Reader struct {
	mutex   sync.Mutex
	started bool // adb wasn't running, so Blackbox ends it afterwards
}

func (r *Reader) begin(adb string) {
	if connection, err := net.DialTimeout("tcp", serverPort, 300*time.Millisecond); err == nil {
		connection.Close()
		return
	}
	r.started = true
	run.Within(oneLimit, adb, "start-server")
}

// Close ends the adb server, but only if Blackbox was the one that started it.
func (r *Reader) Close() {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if adb := Find(); r.started && adb != "" {
		run.Within(oneLimit, adb, "kill-server")
	}
	r.started = false
}

// Phones lists connected phones.
func (r *Reader) Phones() ([]Phone, error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	adb := Find()
	if adb == "" {
		return nil, errors.New("adb isn't here")
	}
	r.begin(adb)
	output, err := run.Within(oneLimit, adb, "devices", "-l")
	if err != nil && len(output) == 0 {
		return nil, errors.New("adb didn't answer")
	}
	return parsePhones(string(output)), nil
}

func parsePhones(text string) []Phone {
	phones := []Phone{}
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) < 2 || !serialShape.MatchString(fields[0]) {
			continue
		}
		phone := Phone{Serial: fields[0]}
		switch {
		case fields[1] == "device":
			phone.State = "ready"
		case fields[1] == "unauthorized" || fields[1] == "authorizing":
			phone.State = "ask"
		case fields[1] == "no" && strings.Contains(line, "permissions"):
			phone.State = "blocked"
		case fields[1] == "offline" || fields[1] == "recovery" || fields[1] == "sideload" || fields[1] == "bootloader":
			phone.State = "offline"
		default:
			continue
		}
		for _, field := range fields[2:] {
			if model, ok := strings.CutPrefix(field, "model:"); ok {
				phone.Model = strings.ReplaceAll(model, "_", " ")
			}
		}
		phones = append(phones, phone)
	}
	return phones
}

// Read asks one phone everything from the list.
func (r *Reader) Read(serial string) (Report, error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	adb := Find()
	if adb == "" || !serialShape.MatchString(serial) {
		return Report{}, errors.New("this phone isn't connected")
	}
	answers := map[string]string{}
	for name, question := range questions {
		answers[name] = ask(adb, serial, question)
	}
	if answers["properties"] == "" {
		return Report{}, errors.New("the phone didn't answer. Check the cable, unlock the screen and try again")
	}
	return understand(answers, time.Now()), nil
}

// ask cuts very long answers, because some phones keep months of crashes.
func ask(adb, serial string, question []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), oneLimit)
	defer cancel()
	command := run.Hidden(ctx, adb, append([]string{"-s", serial, "shell"}, question...)...)
	answer := &limited{}
	command.Stdout = answer
	if command.Run() != nil && answer.Len() == 0 {
		return ""
	}
	return strings.ReplaceAll(answer.String(), "\r\n", "\n")
}

type limited struct{ bytes.Buffer }

func (l *limited) Write(data []byte) (int, error) {
	if room := mostAnswer - l.Len(); room > 0 {
		l.Buffer.Write(data[:min(room, len(data))])
	}
	return len(data), nil
}
