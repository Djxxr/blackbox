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
		"koniec":  func(w *io.PipeWriter) { w.Close() },
	} {
		input, writer := io.Pipe()
		var killed atomic.Bool
		restored := 0
		done := make(chan error)
		go func() {
			done <- watch(input, io.Discard, func(memory []byte) (func() error, error) {
				if string(memory) != "stan" {
					t.Error(string(memory))
				}
				return func() error {
					if !killed.Load() {
						t.Error("najpierw trzeba uciszyć usługę")
					}
					if restored++; restored < 3 {
						return errors.New("magistrala zajęta")
					}
					return nil
				}, nil
			}, func() { killed.Store(true) }, 100*time.Millisecond)
		}()
		io.WriteString(writer, "c3Rhbg==\n")
		for range 5 {
			time.Sleep(40 * time.Millisecond)
			io.WriteString(writer, ".\n")
		}
		if killed.Load() {
			t.Fatal("zadziałał, choć usługa żyła")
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
			return func() error { t.Error("nie było trzeba"); return nil }, nil
		}, func() { t.Error("nie wolno") }, time.Second)
	}()
	io.WriteString(writer, "c3Rhbg==\n"+byeSign+"\n")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// Prawdziwe dwa procesy: test uruchamia sam siebie jako strażnika, a potem przestaje się odzywać.
func TestGuardIsAnotherProcess(t *testing.T) {
	mark := os.Getenv("BLACKBOX_GUARD_MARK")
	if mark != "" {
		Watch(os.Stdin, os.Stdout, func(memory []byte) (func() error, error) {
			if string(memory) == "zły" {
				return nil, errors.New("nie znam tej płyty")
			}
			return func() error { return os.WriteFile(mark, memory, 0o600) }, nil
		}, func() {})
		os.Exit(0)
	}
	mark = filepath.Join(t.TempDir(), "oddane")
	start := func(memory string) (Guarding, error) {
		command := exec.Command(os.Args[0], "-test.run=TestGuardIsAnotherProcess")
		command.Env = append(os.Environ(), "BLACKBOX_GUARD_MARK="+mark)
		return StartGuard(command, []byte(memory))
	}
	if _, err := start("zły"); err == nil || err.Error() != "nie znam tej płyty" {
		t.Fatal(err)
	}
	guard, err := start("stan")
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
		t.Fatal("oddał, choć usługa zamknęła się porządnie")
	}
	if guard, err = start("stan"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(Silence + 2*time.Second)
	if content, _ := os.ReadFile(mark); string(content) != "stan" {
		t.Error("nie oddał po ciszy")
	}
	if guard.Beat() == nil {
		t.Error("service nie zauważyła, że strażnika już nie ma")
	}
}
