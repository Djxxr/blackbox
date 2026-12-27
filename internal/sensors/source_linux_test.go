package sensors

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func files(t *testing.T, content map[string]string) string {
	root := t.TempDir()
	for name, text := range content {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestKernelSensors(t *testing.T) {
	root := files(t, map[string]string{
		"hwmon/hwmon0/name": "k10temp", "hwmon/hwmon0/temp1_input": "61250", "hwmon/hwmon0/temp1_label": "Tctl",
		"hwmon/hwmon1/name": "nct6798", "hwmon/hwmon1/in0_input": "1288", "hwmon/hwmon1/in3_input": "3328",
		"hwmon/hwmon1/in1_input": "1000", "hwmon/hwmon1/fan2_input": "980", "hwmon/hwmon1/fan3_input": "0",
		"hwmon/hwmon2/name": "nvme", "hwmon/hwmon2/device/model": "Samsung SSD 980", "hwmon/hwmon2/temp1_input": "39850", "hwmon/hwmon2/temp1_label": "Composite",
		"hwmon/hwmon3/name": "amdgpu", "hwmon/hwmon3/device/power/runtime_status": "suspended", "hwmon/hwmon3/temp1_input": "50000",
		"hwmon/hwmon4/name": "acpitz", "hwmon/hwmon4/temp1_input": "27800",
		"power_supply/BAT0/manufacturer": "SMP", "power_supply/BAT0/model_name": "DELL 0RJ40", "power_supply/BAT0/capacity": "83",
		"power_supply/BAT0/charge_full": "3400000", "power_supply/BAT0/charge_full_design": "4000000",
		"power_supply/BAT0/voltage_now": "15800000", "power_supply/BAT0/current_now": "500000",
	})
	got := merge((&native{root: root}).read(), nil)
	for _, want := range []Reading{
		{Temperature, CPU, "k10temp", "Tctl", 61.25},
		{Voltage, Board, "nct6798", "Vcore", 1.288},
		{Voltage, Board, "nct6798", "+3.3V", 3.328},
		{Fan, Board, "nct6798", "Wentylator 2", 980},
		{Temperature, Disk, "Samsung SSD 980", "Composite", 39.85},
		{Level, Battery, "SMP DELL 0RJ40", Charge, 83},
		{Level, Battery, "SMP DELL 0RJ40", Health, 85},
		{Power, Battery, "SMP DELL 0RJ40", "Pobór mocy", 7.9},
	} {
		reading, ok := find(got, want.Name)
		if !ok || reading.Kind != want.Kind || reading.Part != want.Part || reading.Device != want.Device || math.Abs(reading.Value-want.Value) > 0.001 {
			t.Errorf("miało być %+v, jest %+v", want, reading)
		}
	}
	if len(got) != 9 { // powyższe i napięcie baterii
		t.Errorf("%d odczytów: %+v", len(got), got)
	}
}
