package diagnose

import (
	"fmt"
	"slices"
	"time"

	"blackbox/internal/events"
	"blackbox/internal/sensors"
)

// heat zamienia okresy na granicy temperatury na issues, po jednym dla każdej części.
func heat(found []sensors.Hot) []Issue {
	var issues []Issue
	for _, part := range []sensors.Part{sensors.CPU, sensors.GPU, sensors.Disk} {
		var own []sensors.Hot
		for _, hot := range found {
			if hot.Part == part {
				own = append(own, hot)
			}
		}
		if len(own) > 0 {
			issues = append(issues, explainHeat(own))
		}
	}
	return issues
}

func explainHeat(found []sensors.Hot) Issue {
	last := found[len(found)-1]
	name := map[sensors.Part]string{sensors.CPU: "CPU", sensors.GPU: "GPU", sensors.Disk: "Dysk"}[last.Part]
	issue := Issue{
		ID: "heat:" + string(last.Part), Area: Hardware, Part: Part(last.Part), Weight: Notable, Count: len(found), Until: last.To,
		Title:   name + " na granicy temperatury",
		Meaning: "Przy takiej temperaturze sprzęt zwykle sam zwalnia, żeby się nie uszkodzić. Komputer działa dalej, ale wolniej i głośniej.",
		Unknown: "Czujnik mówi, jak było gorąco, a nie dlaczego.",
	}
	peak, longest, throttled := 0.0, int64(0), false
	for _, hot := range found {
		issue.Times = append(issue.Times, hot.From)
		peak, longest, throttled = max(peak, hot.Peak), max(longest, hot.To-hot.From), throttled || hot.Throttled
	}
	slices.Reverse(issue.Times)
	issue.Times = issue.Times[:min(len(issue.Times), mostTimes)]
	issue.Facts = append(issue.Facts, fmt.Sprintf("Blackbox zmierzył to %s, ostatnio %s. Najdłużej trwało %s.", times(len(found)), moment(time.UnixMilli(last.From)), length(longest)))
	if peak > 0 {
		issue.Facts = append(issue.Facts, fmt.Sprintf("Najwyższa temperatura to %s°C (%s).", decimal(peak), last.Device))
	}
	if throttled {
		issue.Facts = append(issue.Facts, name+" zgłosił sam, że zwalnia przez temperaturę.")
	}
	issue.Causes = []Cause{
		{"Kurz albo słaby przepływ powietrza", Possible, "To najczęstszy powód, gdy wcześniej było chłodniej."},
		{"Zwykła praca pod dużym obciążeniem", Possible, "Część sprzętu tak zaprojektowano, np. Ryzeny 7000 i nowsze oraz małe laptopy."},
	}
	issue.Steps = []string{
		"Sprawdź, czy wentylatory się kręcą i czy w środku nie ma kurzu.",
		"Porównaj temperaturę w System, Sensors z dniem, gdy było dobrze.",
	}
	switch last.Part {
	case sensors.CPU:
		issue.Causes = append(issue.Causes, Cause{"Wyschnięta pasta albo źle dociśnięte chłodzenie", Weak, "Warto sprawdzić, gdy czyszczenie nie pomogło."})
		issue.Steps = append(issue.Steps, "Jeśli to nie pomoże, wymień pastę termoprzewodzącą.")
	case sensors.Disk:
		issue.Causes[1] = Cause{"Długi, ciągły zapis", Possible, "SSD NVMe mocno grzeją się przy kopiowaniu dużych plików."}
		issue.Steps = append(issue.Steps, "Jeśli dysk M.2 nie ma radiatora, dołóż go.")
	}
	for _, hot := range slices.Backward(found) {
		if len(issue.Records) == mostRecord {
			break
		}
		issue.Records = append(issue.Records, Record{time.UnixMilli(hot.From), "czujnik", []events.Field{
			{Name: "Urządzenie", Value: hot.Device}, {Name: "Najwięcej", Value: decimal(hot.Peak) + "°C"}, {Name: "Czas trwania", Value: length(hot.To - hot.From)},
		}})
	}
	return issue.complete()
}
