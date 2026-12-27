package box

import (
	"time"

	"blackbox/internal/diagnose"
	"blackbox/internal/events"
	"blackbox/internal/stress"
)

const logDelay = 5 * time.Second // system dopisuje błędy sprzętu z opóźnieniem

// Hurry każe czytać czujniki co 2 sekundy, bo w trakcie testu temperatura rośnie szybko.
func (b *Box) Hurry(on bool) {
	b.hurry.Store(on)
	b.Wake()
}

// HardwareErrors czyta dziennik na nowo i liczy błędy sprzętu z podanego okresu.
func (b *Box) HardwareErrors(from, to time.Time) (bad, fixed int) {
	if !b.settings.Get().EventLog {
		return 0, 0
	}
	time.Sleep(logDelay)
	b.readEvents()
	b.mutex.Lock()
	defer b.mutex.Unlock()
	for _, event := range b.events {
		if event.Time.Before(from) || event.Time.After(to.Add(logDelay)) {
			continue
		}
		switch event.Type {
		case events.HardwareError:
			bad++
		case events.HardwareFixed:
			fixed++
		}
	}
	return bad, fixed
}

// Tested powiadamia o wyniku testu stabilności.
func (b *Box) Tested(result stress.Result, _ bool) {
	verdict := result.Verdict()
	b.tell(Alert{Serious: result.Bad() || result.Outcome == stress.Hot, Title: verdict.Title, Text: "Kliknij, żeby zobaczyć wynik testu stabilności.", Place: "hardware/stability"})
}

// tests mówi diagnozie, kiedy komputer był celowo obciążany.
func (b *Box) tests() []diagnose.Test {
	if b.Stress == nil {
		return nil
	}
	var tests []diagnose.Test
	status := b.Stress.Status()
	for _, result := range status.Results {
		tests = append(tests, diagnose.Test{From: result.Started, To: result.Pulse, Where: result.Where(), Bad: result.Bad(), Title: result.Verdict().Title})
	}
	return tests
}
