package sensors

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"blackbox/internal/graphics"
)

// HasBoard says whether the system itself gives the sensors of the board and processor.
const HasBoard = true

type native struct {
	root string
	card *graphics.Reader
}

func newNative() *native { return &native{root: "/sys/class", card: graphics.NewReader()} }

func hwinfo() []Reading { return nil }

func readMapping(string, uintptr) []byte { return nil }

func (n *native) read() []Reading {
	chips, _ := filepath.Glob(n.root + "/hwmon/hwmon*")
	var readings []Reading
	for _, chip := range chips {
		if chipPart(text(chip+"/name")) == GPU && !graphics.Own(chip) {
			continue // an integrated card next to a dedicated one would only confuse
		}
		readings = append(readings, readChip(chip)...)
	}
	if graphics.NVIDIA() {
		readings = append(readings, readCard(n.card)...)
	}
	supplies, _ := filepath.Glob(n.root + "/power_supply/BAT*")
	for _, supply := range supplies {
		readings = append(readings, readBattery(supply)...)
	}
	return readings
}

var (
	input = regexp.MustCompile(`^(temp|in|fan|power|freq)(\d+)_(input|average)$`)
	kinds = map[string]struct {
		kind  Kind
		scale float64
	}{
		"temp": {Temperature, 1e3}, "in": {Voltage, 1e3}, "fan": {Fan, 1}, "power": {Power, 1e6}, "freq": {Clock, 1e6},
	}
	// Nuvoton chips have no descriptions in the kernel. These come from the default configuration of lm-sensors.
	nuvoton = map[string]string{"in0": "Vcore", "in2": "AVCC", "in3": "+3.3V", "in7": "3VSB", "in8": "VBAT"}
)

// chipPart recognizes a chip by the name of its driver. An empty part means that the reading would add nothing:
// the battery has its own source, and acpitz very often shows a number fixed in the BIOS.
func chipPart(name string) Part {
	switch {
	case name == "k10temp" || name == "coretemp" || name == "zenpower" || name == "cpu_thermal" || name == "fam15h_power":
		return CPU
	case name == "amdgpu" || name == "radeon" || name == "nouveau" || name == "i915" || name == "xe":
		return GPU
	case name == "nvme" || name == "drivetemp":
		return Disk
	case name == "jc42" || strings.HasPrefix(name, "spd5"):
		return RAM
	case name == "acpitz" || strings.HasPrefix(name, "BAT") || strings.HasPrefix(name, "AC") || strings.HasPrefix(name, "iwlwifi") || strings.HasPrefix(name, "ucsi"):
		return ""
	}
	return Board
}

func readChip(chip string) []Reading {
	name := text(chip + "/name")
	part := chipPart(name)
	// Asking a sleeping laptop card would wake it up and eat the battery.
	if part == "" || text(chip+"/device/power/runtime_status") == "suspended" {
		return nil
	}
	device := text(chip + "/device/model") // disks have the model name here
	if device == "" {
		device = name
	}
	entries, _ := os.ReadDir(chip)
	var readings []Reading
	for _, entry := range entries {
		match := input.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		label := text(chip + "/" + match[1] + match[2] + "_label")
		if label == "" && match[1] == "in" {
			if label = nuvoton[match[1]+match[2]]; label == "" || !strings.HasPrefix(name, "nct6") {
				continue // a voltage without a description may be unscaled, so it would mislead
			}
		}
		if label == "" {
			label = map[string]string{"temp": "Temperature", "fan": "Fan", "power": "Power draw", "freq": "Clock"}[match[1]]
			if match[2] != "1" || part == Board {
				label += " " + match[2]
			}
		}
		value, err := strconv.ParseFloat(text(chip+"/"+entry.Name()), 64)
		if err != nil {
			continue
		}
		if part == Board && match[1] == "fan" && value == 0 {
			continue // an empty fan header
		}
		unit := kinds[match[1]]
		readings = append(readings, Reading{unit.kind, part, device, label, value / unit.scale})
	}
	return readings
}

func readBattery(supply string) []Reading {
	number := func(name string) float64 {
		value, _ := strconv.ParseFloat(text(supply+"/"+name), 64)
		return value
	}
	device := strings.TrimSpace(text(supply+"/manufacturer") + " " + text(supply+"/model_name"))
	if device == "" {
		device = filepath.Base(supply)
	}
	readings := []Reading{{Level, Battery, device, Charge, number("capacity")}}
	full, design := number("energy_full"), number("energy_full_design")
	if design == 0 {
		full, design = number("charge_full"), number("charge_full_design")
	}
	if design > 0 && full > 0 {
		readings = append(readings, Reading{Level, Battery, device, Health, min(100*full/design, 100)})
	}
	volts := number("voltage_now") / 1e6
	watts := number("power_now") / 1e6
	if watts == 0 {
		watts = number("current_now") / 1e6 * volts
	}
	return append(readings, Reading{Voltage, Battery, device, "Voltage", volts}, Reading{Power, Battery, device, "Power draw", max(watts, -watts)})
}

func text(path string) string {
	content, _ := os.ReadFile(path)
	return strings.TrimSpace(string(content))
}
