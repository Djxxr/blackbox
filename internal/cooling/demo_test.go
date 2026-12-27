//go:build linux

package cooling

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A fake service for working on the window: BLACKBOX_DEMO=1 go test -run TestDemo -timeout 0 ./internal/cooling
func TestDemo(t *testing.T) {
	if os.Getenv("BLACKBOX_DEMO") == "" {
		t.Skip("tylko na życzenie")
	}
	board := &demo{bench: newBench()}
	board.duty = map[string]float64{"ite:0": 45, "ite:1": 40, "ite:2": 42, "ite:3": 0, "ite:4": 100, "nvidia:0": 30}
	board.rpm = map[string]float64{"ite:0": 1300, "ite:1": 800, "ite:2": 780, "ite:4": 2400, "nvidia:0": 0}
	board.stall = map[string]float64{"ite:0": 12, "ite:1": 22, "ite:2": 24, "ite:3": 200}
	os.MkdirAll(directory, 0o755)
	os.MkdirAll(filepath.Dir(socketPath), 0o755)
	os.WriteFile(filepath.Join(directory, userFile), []byte("0"), 0o644)
	c := NewController(board, loadConfig(directory))
	c.config.On = false
	c.Version = os.Getenv("BLACKBOX_DEMO")
	c.Keep = func(config Config) error { return saveConfig(directory, config) }
	c.Guard = func(memory []byte) (Guarding, error) { return &watchman{}, nil }
	if _, err := listen(func(connection readWriter) { c.serveOne(connection) }); err != nil {
		t.Fatal(err)
	}
	exec.Command("true").Run()
	for i := 0; ; i++ {
		load := 0.5 + 0.5*math.Sin(float64(i)/40)
		cooling := board.duty["ite:0"] / 100
		board.temps["cpu"] += (42 + 45*load - 14*cooling - board.temps["cpu"]) * 0.08
		board.temps["gpu"] += (36 + 34*load - board.temps["gpu"]) * 0.04
		board.temps["board/VRM MOS"], board.temps["board/Chipset"], board.temps["board/System #1"] = 44+8*load, 52, 33
		board.physics()
		c.Work(time.Now())
		time.Sleep(Tick)
	}
}

type demo struct{ *bench }

func (d *demo) Name() string { return "Gigabyte Technology Co., Ltd. B550 AORUS ELITE V2" }
func (d *demo) Channels() []Channel {
	return []Channel{{"ite:0", "CPU Fan", RoleCPU, true}, {"ite:1", "System Fan #1", RoleOther, true}, {"ite:2", "System Fan #2", RoleOther, true}, {"ite:3", "System Fan #3", RoleOther, true}, {"ite:4", "CPU Optional Fan", RolePump, true}, {"nvidia:0", "GPU Fan", RoleGPU, true}}
}
func (d *demo) Read() (Now, error) {
	now, err := d.bench.Read()
	delete(now.RPM, "nvidia:0")
	if d.bios {
		now.Duty = map[string]float64{"nvidia:0": 30}
	}
	return now, err
}
