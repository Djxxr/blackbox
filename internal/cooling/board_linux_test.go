package cooling

import (
	"os"
	"path/filepath"
	"testing"

	"blackbox/internal/sensors"
)

func TestSysfs(t *testing.T) {
	root := t.TempDir()
	put := func(name, value string) {
		os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755)
		os.WriteFile(filepath.Join(root, name), []byte(value+"\n"), 0o644)
	}
	for name, value := range map[string]string{
		"hwmon0/name": "amdgpu", "hwmon0/pwm1": "100", "hwmon0/pwm1_enable": "2",
		"hwmon1/name": "nct6798", "hwmon1/pwm1": "120", "hwmon1/pwm1_enable": "5", "hwmon1/fan1_input": "800",
		"hwmon1/pwm2": "150", "hwmon1/pwm2_enable": "5", "hwmon1/fan2_input": "1200", "hwmon1/pwm3": "90", // no enable
	} {
		put(name, value)
	}
	readings := func() []sensors.Reading {
		return []sensors.Reading{{Kind: sensors.Temperature, Part: sensors.CPU, Name: "Tctl", Value: 50}}
	}
	board, err := openSysfs(root, readings)
	if err != nil || len(board.Channels()) != 2 || board.Channels()[1].Role != RoleCPU {
		t.Fatal(err, board.Channels())
	}
	read := func(name string) string { return content(filepath.Join(root, name)) }
	if board.Set("nct6798:pwm1", 40) != nil || read("hwmon1/pwm1") != "102" || read("hwmon1/pwm1_enable") != "1" || read("hwmon1/pwm2_enable") != "5" {
		t.Error(read("hwmon1/pwm1"), read("hwmon1/pwm1_enable"))
	}
	if now, err := board.Read(); err != nil || now.Duty["nct6798:pwm1"] != 40 || now.RPM["nct6798:pwm2"] != 1200 || now.Temperatures["cpu"] != 50 {
		t.Errorf("%+v %v", now, err)
	}
	if board.Set("amdgpu:pwm1", 40) == nil || board.Set("nct6798:pwm9", 40) == nil {
		t.Error("someone else's header was moved")
	}
	os.Rename(filepath.Join(root, "hwmon1"), filepath.Join(root, "hwmon7")) // numbers may change after sleep
	if err := restoreSysfs(root, board.origin); err != nil || read("hwmon7/pwm1_enable") != "5" || read("hwmon7/pwm1") != "120" {
		t.Error(err, read("hwmon7/pwm1_enable"))
	}
	if restoreSysfs(root, map[string][2]string{"../../etc:pwm1": {"1", "1"}}) == nil {
		t.Error("a bad record of the state was accepted")
	}
}
