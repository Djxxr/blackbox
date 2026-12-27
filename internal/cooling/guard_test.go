package cooling

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestGuardRestoresAfterSilence(t *testing.T) {
	for name, act := range map[string]func(*io.PipeWriter){
		"silence": func(*io.PipeWriter) {},
		"end":     func(w *io.PipeWriter) { w.Close() },
	} {
		input, writer := io.Pipe()
		var killed atomic.Bool
		restored := 0
		done := make(chan error)
		go func() {
			done <- watch(input, io.Discard, func(memory []byte) (func() error, error) {
				if string(memory) != "state" {
					t.Error(string(memory))
				}
				return func() error {
					if !killed.Load() {
						t.Error("the service has to be silenced first")
					}
					if restored++; restored < 3 {
						return errors.New("the bus is busy")
					}
					return nil
				}, nil
			}, func() { killed.Store(true) }, 100*time.Millisecond)
		}()
		io.WriteString(writer, "c3RhdGU=\n")
		for range 5 {
			time.Sleep(40 * time.Millisecond)
			io.WriteString(writer, ".\n")
		}
		if killed.Load() {
			t.Fatal("it acted although the service was alive")
		}
		act(writer)
		if <-done; restored != 3 {
			t.Error(name, restored)
		}
	}
}

func TestGuardLeavesQuietly(t *testing.T) {
	input, writer := io.Pipe()
	done := make(chan error)
	go func() {
		done <- watch(input, io.Discard, func([]byte) (func() error, error) {
			return func() error { t.Error("it wasn't needed"); return nil }, nil
		}, func() { t.Error("not allowed") }, time.Second)
	}()
	io.WriteString(writer, "c3RhdGU=\n"+byeSign+"\n")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// Two real processes: the test runs itself as the guard and then stops talking.
func TestGuardIsAnotherProcess(t *testing.T) {
	mark := os.Getenv("BLACKBOX_GUARD_MARK")
	if mark != "" {
		Watch(os.Stdin, os.Stdout, func(memory []byte) (func() error, error) {
			if string(memory) == "bad" {
				return nil, errors.New("I don't know this board")
			}
			return func() error { return os.WriteFile(mark, memory, 0o600) }, nil
		}, func() {})
		os.Exit(0)
	}
	mark = filepath.Join(t.TempDir(), "handed back")
	start := func(memory string) (Guarding, error) {
		command := exec.Command(os.Args[0], "-test.run=TestGuardIsAnotherProcess")
		command.Env = append(os.Environ(), "BLACKBOX_GUARD_MARK="+mark)
		return StartGuard(command, []byte(memory))
	}
	if _, err := start("bad"); err == nil || err.Error() != "I don't know this board" {
		t.Fatal(err)
	}
	guard, err := start("state")
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := guard.Beat(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	guard.Close()
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("it handed back although the service closed properly")
	}
	if guard, err = start("state"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(Silence + 2*time.Second)
	if content, _ := os.ReadFile(mark); string(content) != "state" {
		t.Error("it didn't hand back after silence")
	}
	if guard.Beat() == nil {
		t.Error("the service didn't notice that the guard is gone")
	}
}
