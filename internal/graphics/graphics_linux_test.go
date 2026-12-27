package graphics

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func plant(t *testing.T, files map[string]string) string {
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestNVIDIAWinsWithTheCardInsideRyzen(t *testing.T) {
	root := plant(t, map[string]string{
		"0000:01:00.0/class": "0x030000", "0000:01:00.0/vendor": "0x10de", "0000:01:00.0/device": "0x2882",
		"0000:0e:00.0/class": "0x030000", "0000:0e:00.0/vendor": "0x1002", "0000:0e:00.0/device": "0x164e",
		"0000:0e:00.0/mem_info_vram_total": "17179869184", "0000:0e:00.0/gpu_busy_percent": "4",
		"0000:0e:00.0/hwmon/hwmon3/in1_label": "vddnb",
		"0000:00:1f.3/class":                  "0x040300", "0000:00:1f.3/vendor": "0x8086",
	})
	cards := find(root)
	if len(cards) != 2 || !nvidia(cards[0].Name) || cards[0].Inside || !cards[1].Inside {
		t.Fatalf("%+v", cards)
	}
	before := listed
	defer func() { listed = before }()
	listed = func() []Card { return cards }
	state, ok := NewReader().Read(true)
	if ok || state.Load != 0 { // without nvidia-smi there has to be no reading, not 4% from the integrated card
		t.Fatalf("%+v %v", state, ok)
	}
	os.MkdirAll(cards[0].id+"/power", 0o755)
	os.WriteFile(cards[0].id+"/power/runtime_status", []byte("suspended\n"), 0o644)
	if state, ok := NewReader().Read(true); !ok || state.Load != 0 {
		t.Fatal("uśpiona karta nic nie robi", state, ok)
	}
}

func TestRadeonIsReadFromTheKernel(t *testing.T) {
	root := plant(t, map[string]string{
		"0000:00:02.0/class": "0x030000", "0000:00:02.0/vendor": "0x8086",
		"0000:03:00.0/class": "0x030000", "0000:03:00.0/vendor": "0x1002", "0000:03:00.0/mem_info_vram_total": "8573157376",
		"0000:03:00.0/gpu_busy_percent": "37", "0000:03:00.0/hwmon/hwmon2/temp1_input": "61000",
	})
	before := listed
	defer func() { listed = before }()
	listed = func() []Card { return find(root) }
	if state, ok := NewReader().Read(false); !ok || state.Load != 37 || state.Temperature != 61 {
		t.Fatalf("%+v %v", state, ok)
	}
	if !Own(root + "/0000:03:00.0/hwmon/hwmon2/nic") {
		t.Log("brak dowiązania znaczy: i don't know, więc pokaż")
	}
}

func TestLineFromTheNVIDIADriver(t *testing.T) {
	state, ok := parseSMI("97, 64, 45, 112.35, 2745, 5120, 0x0000000000000020\n")
	if !ok || state.Load != 97 || state.Temperature != 64 || state.Fan != 45 || !state.FanPercent || state.Power != 112.35 || state.Clock != 2745 || state.MemoryUsed != 5120 || !state.Throttled {
		t.Fatalf("%+v", state)
	}
	state, ok = parseSMI("0, 41, [N/A], [N/A], 210, 8, 0x0000000000000001")
	if !ok || state.FanPercent || state.Power != 0 || state.Throttled {
		t.Fatalf("%+v", state)
	}
	for _, line := range []string{"", "NVIDIA-SMI has failed because it couldn't communicate with the NVIDIA driver.", "[N/A], 41, 0, 0, 0, 0"} {
		if _, ok := parseSMI(line); ok {
			t.Error(line)
		}
	}
}

func TestOneProcessServesManyReadings(t *testing.T) {
	folder := t.TempDir()
	path := folder + "/nvidia-smi"
	os.WriteFile(path, []byte("#!/bin/sh\necho x >> "+folder+"/runs\nwhile :; do echo '55, 60, 40, 100.0, 2000, 4000, 0x0'; sleep 0.1; done\n"), 0o755)
	reader := smiReader{running: true, first: make(chan struct{}), asked: time.Now()}
	done := make(chan struct{})
	go func() { reader.stream(path, "0000:01:00.0", reader.first); close(done) }()
	for range 20 {
		if state, ok := reader.read("0000:01:00.0"); !ok || state.Load != 55 {
			t.Fatalf("%+v %v", state, ok)
		}
	}
	reader.mutex.Lock()
	reader.asked = time.Now().Add(-2 * smiUnused)
	reader.mutex.Unlock()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("proces został, choć nikt nie pyta")
	}
	if runs, _ := os.ReadFile(folder + "/runs"); strings.Count(string(runs), "x") != 1 {
		t.Fatalf("%q", runs)
	}
}

func TestNameFromTheListOfDevices(t *testing.T) {
	list := "# spis\n1002  Advanced Micro Devices\n\t164e  Raphael\n10de  NVIDIA Corporation\n\t2882  AD107 [GeForce RTX 4060]\n\t\t1043 1234  Podsystem\n10df  Emulex\n\t2882  Inne\n"
	if got := lookUp(bufio.NewScanner(strings.NewReader(list)), "10de", "2882"); got != "GeForce RTX 4060" {
		t.Fatal(got)
	}
	if got := lookUp(bufio.NewScanner(strings.NewReader(list)), "1002", "2882"); got != "" {
		t.Fatal(got)
	}
}
