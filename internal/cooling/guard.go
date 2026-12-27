package cooling

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

// The guard is a second process with its own connection to the hardware. The service speaks to it every second.
// When it goes silent or disappears, the guard kills it, so that it writes nothing more, and gives the fans back to the BIOS.

const (
	CommandGuard = "cooling-guard"
	Silence      = 5 * time.Second
	guardStart   = 10 * time.Second

	saidReady = "ready"
	beatSign  = "."
	byeSign   = "done"
)

type guard struct {
	command *exec.Cmd
	input   io.WriteCloser
	heard   atomic.Int64 // when the guard last confirmed
	gone    chan struct{}
	send    chan string
}

// StartGuard starts the guard and waits until it confirms that it can restore the given state.
func StartGuard(command *exec.Cmd, memory []byte) (Guarding, error) {
	input, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := command.Start(); err != nil {
		return nil, err
	}
	g := &guard{command: command, input: input, gone: make(chan struct{}), send: make(chan string, 4)}
	ready := make(chan string, 1)
	go func() {
		lines := bufio.NewScanner(output)
		if lines.Scan() {
			ready <- lines.Text()
		}
		for lines.Scan() {
			g.heard.Store(time.Now().UnixNano())
		}
		command.Wait()
		close(g.gone)
	}()
	go func() { // a write to the pipe could hang together with the guard, so it has its own thread
		for text := range g.send {
			io.WriteString(input, text+"\n")
		}
		input.Close()
	}()
	g.send <- base64.StdEncoding.EncodeToString(memory)
	select {
	case answer := <-ready:
		if answer != saidReady {
			command.Process.Kill()
			return nil, errors.New(answer)
		}
	case <-g.gone:
		return nil, errors.New("it exited right away")
	case <-time.After(guardStart):
		command.Process.Kill()
		return nil, errors.New("it didn't respond in time")
	}
	g.heard.Store(time.Now().UnixNano())
	return g, nil
}

func (g *guard) Beat() error {
	select {
	case <-g.gone:
		return errors.New("the watchdog disappeared")
	default:
	}
	if time.Since(time.Unix(0, g.heard.Load())) > Silence {
		return errors.New("the watchdog isn't responding")
	}
	select {
	case g.send <- beatSign:
		return nil
	default:
		return errors.New("the watchdog isn't listening")
	}
}

func (g *guard) Close() {
	select {
	case g.send <- byeSign:
	default:
	}
	close(g.send)
	select {
	case <-g.gone:
	case <-time.After(2 * time.Second):
		g.command.Process.Kill()
	}
}

// Watch is the guard's work. `prepare` opens the hardware and returns the action that hands control back, and `kill` ends the service.
func Watch(input io.Reader, output io.Writer, prepare func(memory []byte) (func() error, error), kill func()) error {
	return watch(input, output, prepare, kill, Silence)
}

func watch(input io.Reader, output io.Writer, prepare func([]byte) (func() error, error), kill func(), silence time.Duration) error {
	lines := make(chan string)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(input)
		scanner.Buffer(nil, 1<<20)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()
	first, ok := <-lines
	if !ok {
		return errors.New("the service said nothing")
	}
	memory, err := base64.StdEncoding.DecodeString(first)
	var restore func() error
	if err == nil {
		restore, err = prepare(memory)
	}
	if err != nil {
		fmt.Fprintln(output, strings.ReplaceAll(err.Error(), "\n", " "))
		return err
	}
	fmt.Fprintln(output, saidReady)
	timer := time.NewTimer(silence)
	defer timer.Stop()
	for {
		select {
		case line, ok := <-lines:
			if ok && line == byeSign {
				return nil
			}
			if ok {
				timer.Reset(silence)
				fmt.Fprintln(output, beatSign)
				continue
			}
		case <-timer.C:
		}
		kill()
		for range 40 {
			if err = restore(); err == nil {
				return errors.New("the service went silent, so the fans went back to the BIOS")
			}
			time.Sleep(silence / 20)
		}
		return err
	}
}
