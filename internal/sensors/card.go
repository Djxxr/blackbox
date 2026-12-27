package sensors

import "blackbox/internal/graphics"

// readCard turns the state of the main card into readings.
func readCard(card *graphics.Reader) []Reading {
	cards := graphics.Cards()
	state, ok := card.Read(true)
	if !ok || len(cards) == 0 {
		return nil
	}
	name := cards[0].Name
	var readings []Reading
	add := func(kind Kind, label string, value float64) {
		if value > 0 {
			readings = append(readings, Reading{kind, GPU, name, label, value})
		}
	}
	add(Temperature, "GPU", state.Temperature)
	add(Power, "Power draw", state.Power)
	add(Clock, "Clock", state.Clock)
	if state.FanPercent && state.Temperature > 0 {
		readings = append(readings, Reading{Speed, GPU, name, "Fan", state.Fan})
	} else {
		add(Fan, "Fan", state.Fan)
	}
	if state.Throttled {
		add(Flag, Throttling, 1)
	}
	return readings
}
