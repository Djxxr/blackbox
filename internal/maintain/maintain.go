// Package maintain runs the repair and clean-up tools of the system itself.
//
// The list is closed: the process with administrator rights accepts only the name of a task, never commands.
package maintain

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"blackbox/internal/run"
)

const (
	Command = "maintain"
	Limit   = 90 * time.Minute // checking a large HDD really takes this long
	Pulse   = 3 * time.Second

	mostLines = 14
	mostText  = 1200
)

// Kind says whether a task only checks or also changes something.
type Kind string

const (
	Check  Kind = "check"
	Repair Kind = "repair"
	Tidy   Kind = "tidy"
)

type Job struct {
	ID    string `json:"id"`
	Kind  Kind   `json:"kind"`
	Title string `json:"title"`
	Note  string `json:"note"`
	Took  string `json:"took"` // how long it usually takes
	Tool  string `json:"tool"` // what will really be run

	program   string
	arguments []string
	verdict   func(code int, text string) string // a sentence about the result, empty when the code says nothing certain
}

// Result is the result of one task.
type Result struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Took    int64     `json:"took"` // milisekundy
	OK      bool      `json:"ok"`
	Verdict string    `json:"verdict"`
	Output  string    `json:"output"`
}

func Jobs() []Job { return jobs() }

func Find(id string) (Job, bool) {
	for _, job := range jobs() {
		if job.ID == id {
			return job, true
		}
	}
	return Job{}, false
}

var percent = regexp.MustCompile(`(\d{1,3})(?:[.,]\d+)?\s?%`)

// Run does the task and keeps giving the progress in percent, or -1 when the tool doesn't show it.
func (j Job) Run(progress func(int)) Result {
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), Limit)
	defer cancel()
	var buffer safeBuffer
	command := run.Hidden(ctx, j.program, j.arguments...)
	command.Stdout, command.Stderr = &buffer, &buffer
	done := make(chan error, 1)
	err := command.Start()
	if err == nil {
		go func() { done <- command.Wait() }()
		ticker := time.NewTicker(Pulse)
		defer ticker.Stop()
		for waiting := true; waiting; {
			select {
			case err = <-done:
				waiting = false
			case <-ticker.C:
				progress(lastPercent(run.Decode(buffer.copy())))
			}
		}
	}
	text := string(run.Decode(buffer.copy()))
	result := Result{ID: j.ID, At: started, Took: time.Since(started).Milliseconds(), OK: err == nil, Output: tail(text)}
	code := 0
	var failed *exec.ExitError
	switch {
	case ctx.Err() != nil:
		result.OK, result.Verdict = false, "It took too long, so the task was stopped."
		return result
	case errors.As(err, &failed):
		code = failed.ExitCode()
	case err != nil:
		result.Verdict = "The tool couldn't be started: " + err.Error()
		return result
	}
	if j.verdict != nil {
		result.Verdict = j.verdict(code, text)
	}
	return result
}

type safeBuffer struct {
	mutex sync.Mutex
	data  []byte
}

func (b *safeBuffer) Write(data []byte) (int, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	b.data = append(b.data, data...)
	return len(data), nil
}

func (b *safeBuffer) copy() []byte {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return append([]byte{}, b.data...)
}

func lastPercent(text []byte) int {
	found := percent.FindAllSubmatch(text, -1)
	if len(found) == 0 {
		return -1
	}
	value := 0
	for _, digit := range found[len(found)-1][1] {
		value = value*10 + int(digit-'0')
	}
	return min(value, 100)
}

// tail keeps the end of the output without progress lines, because that part says how it ended.
func tail(text string) string {
	var lines []string
	for line := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(strings.ReplaceAll(line, "\x00", ""))
		if line == "" || percent.MatchString(line) && len(line) < 90 {
			continue
		}
		lines = append(lines, line)
	}
	result := strings.Join(lines[max(0, len(lines)-mostLines):], "\n")
	if runes := []rune(result); len(runes) > mostText {
		result = string(runes[len(runes)-mostText:])
	}
	return result
}
