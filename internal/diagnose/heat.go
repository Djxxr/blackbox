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
	name := map[sensors.Part]string{sensors.CPU: "CPU", sensors.GPU: "GPU", sensors.Disk: "Disk"}[last.Part]
	issue := Issue{
		ID: "heat:" + string(last.Part), Area: Hardware, Part: Part(last.Part), Weight: Notable, Count: len(found), Until: last.To,
		Title:   name + " at its temperature limit",
		Meaning: "At this temperature hardware usually slows itself down to avoid damage. The computer keeps working, but slower and louder.",
		Unknown: "The sensor says how hot it was, not why.",
	}
	peak, longest, throttled := 0.0, int64(0), false
	for _, hot := range found {
		issue.Times = append(issue.Times, hot.From)
		peak, longest, throttled = max(peak, hot.Peak), max(longest, hot.To-hot.From), throttled || hot.Throttled
	}
	slices.Reverse(issue.Times)
	issue.Times = issue.Times[:min(len(issue.Times), mostTimes)]
	issue.Facts = append(issue.Facts, fmt.Sprintf("Blackbox measured this %s, most recently %s. The longest lasted %s.", times(len(found)), moment(time.UnixMilli(last.From)), length(longest)))
	if peak > 0 {
		issue.Facts = append(issue.Facts, fmt.Sprintf("The highest temperature was %s°C (%s).", decimal(peak), last.Device))
	}
	if throttled {
		issue.Facts = append(issue.Facts, name+" itself reported slowing down because of temperature.")
	}
	issue.Causes = []Cause{
		{"Dust or poor airflow", Possible, "The most common reason if it used to run cooler."},
		{"Normal work under heavy load", Possible, "Some hardware is designed this way, e.g. Ryzen 7000 and newer, and small laptops."},
	}
	issue.Steps = []string{
		"Check that the fans spin and that there is no dust inside.",
		"Compare the temperature in System, Sensors with a day when it was fine.",
	}
	switch last.Part {
	case sensors.CPU:
		issue.Causes = append(issue.Causes, Cause{"Dried-out paste or a badly seated cooler", Weak, "Worth checking if cleaning didn't help."})
		issue.Steps = append(issue.Steps, "If that doesn't help, replace the thermal paste.")
	case sensors.Disk:
		issue.Causes[1] = Cause{"A long continuous write", Possible, "NVMe SSDs get very hot when copying large files."}
		issue.Steps = append(issue.Steps, "If the M.2 drive has no heatsink, add one.")
	}
	for _, hot := range slices.Backward(found) {
		if len(issue.Records) == mostRecord {
			break
		}
		issue.Records = append(issue.Records, Record{time.UnixMilli(hot.From), "sensor", []events.Field{
			{Name: "Device", Value: hot.Device}, {Name: "Highest", Value: decimal(hot.Peak) + "°C"}, {Name: "Duration", Value: length(hot.To - hot.From)},
		}})
	}
	return issue.complete()
}
