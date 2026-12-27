package diagnose

import (
	"fmt"
	"strings"
	"time"
)

var months = []string{
	"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December",
}

func date(at time.Time) string {
	at = at.Local()
	return fmt.Sprintf("%d %s", at.Day(), months[at.Month()-1])
}

func moment(at time.Time) string { return date(at) + " at " + at.Local().Format("15:04") }

func share(permille int) string { return fmt.Sprintf("%d%%", (permille+5)/10) }

func length(milliseconds int64) string {
	seconds := max(1, milliseconds/1000)
	switch {
	case seconds < 60:
		return fmt.Sprintf("%d s", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%d min %d s", seconds/60, seconds%60)
	}
	return fmt.Sprintf("%d h %d min", seconds/3600, seconds%3600/60)
}

// decimal writes a number with a decimal separator.
func decimal(value float64) string { return fmt.Sprintf("%.1f", value) }

func volts(value float64) string {
	return fmt.Sprintf("%.2f V", value)
}

func times(count int) string {
	if count == 1 {
		return "once"
	}
	return fmt.Sprintf("%d times", count)
}

// plain removes the .exe ending, which says nothing to someone looking for the name of a game.
func plain(program string) string {
	if len(program) > 4 && strings.EqualFold(program[len(program)-4:], ".exe") {
		return program[:len(program)-4]
	}
	return program
}
