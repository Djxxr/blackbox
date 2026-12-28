package cooling

import (
	"strings"

	"blackbox/internal/sensors"
)

func Temperatures(readings []sensors.Reading) map[string]float64 {
	found := map[string]float64{}
	put := func(id string, value float64) {
		if before, known := found[id]; (!known || value > before) && value > 0 && value < 150 {
			found[id] = value
		}
	}
	for _, reading := range readings {
		if reading.Kind != sensors.Temperature {
			continue
		}
		switch reading.Part {
		case sensors.CPU:
			put("cpu", reading.Value)
		case sensors.GPU:
			put("gpu", reading.Value)
		case sensors.Board:
			if !strings.EqualFold(reading.Name, "CPU") {
				put("board/"+reading.Name, reading.Value)
			}
		}
	}
	return found
}

func guess(name string) Role {
	name = strings.ToLower(name)
	switch {
	case strings.Contains(name, "pump") || strings.Contains(name, "aio") || strings.Contains(name, "opt"):
		return RolePump
	case strings.Contains(name, "cpu"):
		return RoleCPU
	case strings.Contains(name, "gpu"):
		return RoleGPU
	}
	return RoleOther
}
