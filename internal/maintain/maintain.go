// Package maintain uruchamia narzędzia naprawcze i porządkowe samego systemu.
//
// Lista jest zamknięta: proces z prawami administratora przyjmuje tylko nazwę zadania, nigdy polecenia.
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
	Limit   = 90 * time.Minute // sprawdzanie dużego HDD naprawdę tyle trwa
	Pulse   = 3 * time.Second

	mostLines = 14
	mostText  = 1200
)

// Kind mówi, czy zadanie tylko sprawdza, czy też coś zmienia.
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
	Took  string `json:"took"` // ile zwykle trwa
	Tool  string `json:"tool"` // co naprawdę zostanie uruchomione

	program   string
	arguments []string
	verdict   func(code int, text string) string // zdanie o wyniku, puste gdy kod nic pewnego nie mówi
}

// Result to wynik jednego zadania.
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

// Run wykonuje zadanie i co chwilę podaje postęp w procentach albo -1, gdy narzędzie go nie pokazuje.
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
		result.OK, result.Verdict = false, "Trwało to za długo, więc zadanie zostało przerwane."
		return result
	case errors.As(err, &failed):
		code = failed.ExitCode()
	case err != nil:
		result.Verdict = "Nie udało się uruchomić narzędzia: " + err.Error()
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

// tail zostawia końcówkę wyniku bez linii z postępem, bo to ona mówi, jak się skończyło.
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
