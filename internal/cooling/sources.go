package cooling

import (
	"strings"

	"blackbox/internal/sensors"
)

// Temperatures wybiera z odczytów to, na czym mogą opierać się krzywe. Tych samych nazw używa sterowanie i podgląd z nagrań.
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
			if !strings.EqualFold(reading.Name, "CPU") { // płyta mierzy CPU gorzej niż on sam
				put("board/"+reading.Name, reading.Value)
			}
		}
	}
	return found
}

// guess zgaduje rolę z nazwy złącza. Gdy może to być pompa, przyjmuje pompę, bo ta pomyłka kosztuje najwyżej hałas.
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
