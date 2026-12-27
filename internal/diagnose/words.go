package diagnose

import (
	"fmt"
	"strings"
	"time"
)

var months = []string{
	"stycznia", "lutego", "marca", "kwietnia", "maja", "czerwca",
	"lipca", "sierpnia", "września", "października", "listopada", "grudnia",
}

func date(at time.Time) string {
	at = at.Local()
	return fmt.Sprintf("%d %s", at.Day(), months[at.Month()-1])
}

func moment(at time.Time) string { return date(at) + " o " + at.Local().Format("15:04") }

func share(permille int) string { return fmt.Sprintf("%d%%", (permille+5)/10) }

func length(milliseconds int64) string {
	seconds := max(1, milliseconds/1000)
	switch {
	case seconds < 60:
		return fmt.Sprintf("%d s", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%d min %d s", seconds/60, seconds%60)
	}
	return fmt.Sprintf("%d godz. %d min", seconds/3600, seconds%3600/60)
}

// decimal pisze liczbę z polskim przecinkiem.
func decimal(value float64) string { return strings.Replace(fmt.Sprintf("%.1f", value), ".", ",", 1) }

func volts(value float64) string {
	return strings.Replace(fmt.Sprintf("%.2f V", value), ".", ",", 1)
}

func times(count int) string {
	if count == 1 {
		return "raz"
	}
	return fmt.Sprintf("%d razy", count)
}

// plain usuwa końcówkę .exe, która nic nie mówi komuś, kto szuka nazwy gry.
func plain(program string) string {
	if len(program) > 4 && strings.EqualFold(program[len(program)-4:], ".exe") {
		return program[:len(program)-4]
	}
	return program
}
