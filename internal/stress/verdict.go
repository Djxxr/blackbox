package stress

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"blackbox/internal/diagnose"
)

// Verdict is the result of the test in plain language.
type Verdict struct {
	Title   string           `json:"title"`
	Text    string           `json:"text"`
	Facts   []string         `json:"facts"`
	Causes  []diagnose.Cause `json:"causes"`
	Steps   []string         `json:"steps"`
	Unknown string           `json:"unknown"`
}

const (
	hotCPU  = 90
	sagging = 11.6 // V, the standard ends at 11.4
)

func (r Result) phase() Phase {
	if r.Phase < len(r.Phases) {
		return r.Phases[r.Phase]
	}
	return Phase{}
}

// Where names the stage at which the test ended.
func (r Result) Where() string { return r.phase().Title }

func (r Result) checked() []string {
	var done []string
	for _, phase := range r.Phases {
		if phase.Outcome == "done" {
			done = append(done, phase.Title)
		}
	}
	return done
}

func (r Result) Verdict() Verdict {
	verdict := Verdict{Facts: []string{}, Causes: []diagnose.Cause{}, Steps: []string{}}
	fact := func(format string, values ...any) {
		verdict.Facts = append(verdict.Facts, fmt.Sprintf(format, values...))
	}
	cause := func(strength diagnose.Strength, text, why string) {
		verdict.Causes = append(verdict.Causes, diagnose.Cause{Text: text, Strength: strength, Why: why})
	}
	step := func(steps ...string) { verdict.Steps = append(verdict.Steps, steps...) }

	for _, fault := range r.Faults {
		where := ""
		if fault.Core >= 0 {
			where = fmt.Sprintf(" (CPU thread %d)", fault.Core)
		}
		fact("%s, stage “%s”%s. Times: %d.", fault.Text, r.title(fault.Phase), where, fault.Count)
	}
	if r.Hardware > 0 {
		fact("During the test the system recorded hardware errors (WHEA): %d.", r.Hardware)
	}
	if r.Memory > 0 {
		fact("RAM checked: %s GB of %s GB, %s GB read and written in total.", decimal(float64(r.Memory)/1024, 1), decimal(float64(r.Total)/1024, 1), thousands(r.Checked/1024))
	}
	if r.Checks > 0 {
		fact("CPU calculations compared: %s.", thousands(r.Checks))
	}
	if r.MaxCPU > 0 {
		fact("Highest CPU temperature: %.0f°C.", r.MaxCPU)
	}
	if r.MaxGPU > 0 {
		fact("Highest GPU temperature: %.0f°C.", r.MaxGPU)
	}
	if r.Low12 > 0 {
		text := "Lowest +12 V during the test: " + decimal(r.Low12, 2) + " V"
		if r.Idle12 > 0 {
			text += ", " + decimal(r.Idle12, 2) + " V before the test"
		}
		fact("%s.", text)
	}

	in := func(part string) bool {
		return slices.ContainsFunc(r.Faults, func(fault Fault) bool { return strings.HasPrefix(fault.Phase, part) })
	}
	says := func(text string) bool {
		return slices.ContainsFunc(r.Faults, func(fault Fault) bool { return strings.Contains(fault.Text, text) })
	}
	memory, graphics := says("RAM"), says("GPU") || in("gpu")
	processor := says("calculations")
	power := func() {
		if r.Low12 > 0 && r.Low12 < sagging {
			cause(diagnose.Possible, "Power supply", fmt.Sprintf("Under load +12 V dropped to %s V.", decimal(r.Low12, 2)))
		}
	}
	switch r.Outcome {
	case Passed:
		verdict.Title = "The test finished without errors"
		verdict.Text = "The computer withstood the load and never made a mistake."
		if r.MaxCPU >= hotCPU {
			cause(diagnose.Possible, "CPU cooling at its limit", fmt.Sprintf("The CPU reached %.0f°C. It isn't an error, but at that temperature it usually already slows down.", r.MaxCPU))
			step("Clean the heatsink and check that the fans spin.")
		}
		power()
		verdict.Unknown = "No errors doesn't prove that the computer is fully stable. A rare error may show up only after many hours. RAM used by the system can't be checked from here."
		if slices.Contains(r.Parts, RAM) {
			step("If Blue Screens keep coming back, check all the RAM with MemTest86, started from a USB stick.")
		}
	case Failed:
		verdict.Title = "The computer made a mistake"
		verdict.Text = "Healthy hardware always gives the same answer to the same question. Here it didn't, and errors like that end in crashes, Blue Screens and damaged files."
		if len(r.Faults) == 0 {
			verdict.Title, verdict.Text = "The test passed, but the system recorded hardware errors", "The calculations matched, but Windows or the kernel reported WHEA errors during that time."
			cause(diagnose.Possible, "Overclocking, XMP or a worn component", "The processor or motherboard itself leaves entries like these.")
		}
		if processor {
			cause(diagnose.Strong, "Unstable CPU", "The result of the calculations themselves was wrong.")
			step("Turn off overclocking, PBO and Curve Optimizer or undervolting in the BIOS, then repeat the test.")
		}
		if memory {
			cause(diagnose.Strong, "Unstable RAM", "RAM gave back different data than it received.")
			cause(diagnose.Possible, "The memory controller in the CPU", "With fast RAM it can be the weaker link.")
			step("Turn off XMP or EXPO in the BIOS and repeat the test.", "Then test one stick at a time to find the faulty one.")
		} else if processor {
			cause(diagnose.Possible, "Unstable RAM", "Bad data from RAM can also spoil the calculations.")
			step("Turn off XMP or EXPO if putting the CPU back to normal settings doesn't help.")
		}
		if graphics {
			cause(diagnose.Strong, "Unstable graphics card", "The error came up while the GPU was under load.")
			cause(diagnose.Possible, "GPU driver", "The driver alone can also cause a card reset.")
			step("Remove GPU overclocking, including the factory “OC mode” in the manufacturer's program.", "Reinstall the GPU driver.")
		}
		if says("ended suddenly") {
			cause(diagnose.Possible, "Unstable CPU or RAM", "The load process ended for no reason, and it only does simple calculations.")
			step("Repeat the test. If it happens again, turn off XMP and overclocking.")
		}
		power()
		if len(verdict.Steps) == 0 {
			step("Turn off XMP and overclocking, then repeat the test.")
		}
		step("Back up important files until the computer is stable again.")
		verdict.Unknown = "The test shows that something makes mistakes, but not always which part. Only a repeat after changing one thing gives certainty."
	case Crashed:
		verdict.Title = fmt.Sprintf("The computer didn't survive the test, stage “%s”", r.Where())
		verdict.Text = fmt.Sprintf("The last sign of life came %s after the stage started, then the computer restarted.", spell(r.Pulse.Sub(r.PhaseAt)))
		switch r.phase().ID {
		case "ram":
			cause(diagnose.Strong, "RAM or XMP", "The computer went down while mainly RAM was working.")
		case "cpu-all":
			cause(diagnose.Possible, "Cooling, power supply or CPU overclocking", "This stage draws the most power and heats the CPU the most.")
		case "cpu-each":
			cause(diagnose.Possible, "CPU voltage too low at the highest clocks", "This is how a too aggressive Curve Optimizer or undervolting shows up.")
		case "gpu":
			cause(diagnose.Strong, "The graphics card, its driver or the power supply", "The computer went down while mainly the GPU was working.")
		default:
			cause(diagnose.Possible, "Power supply", "The computer went down only when everything was working at once.")
		}
		if r.MaxCPU >= hotCPU {
			cause(diagnose.Possible, "CPU overheating", fmt.Sprintf("It was at %.0f°C before the end.", r.MaxCPU))
		}
		power()
		step("Go to Issues: after a Blue Screen the error code will be there, and after a power loss just the sudden power-off.",
			"Turn off XMP and overclocking in the BIOS, then repeat the same test.", "If it goes down again, test one part at a time to narrow down the culprit.")
		verdict.Unknown = "If someone restarted the computer at that time or the power went out, this result means nothing."
	case Hot:
		verdict.Title = "The test stopped because it got too hot"
		verdict.Text = fmt.Sprintf("Blackbox stops at %d°C on the CPU and %d°C on the GPU.", cpuLimit, gpuLimit)
		cause(diagnose.Strong, "Not enough cooling", "The temperature rose right up to the limit, although hardware usually slows itself down by then.")
		step("Check that the fans spin, and clean out the dust.", "If the CPU cooler is a few years old, replace the thermal paste.",
			"Place a laptop on a hard surface. High temperatures under full load are common there.")
		if len(r.Faults) > 0 {
			verdict.Text += " Before that the test also found errors."
		}
	case Interrupted:
		verdict.Title, verdict.Text = "The test broke off", "Blackbox was closed while it ran, so this says nothing about stability."
		step("Run the test again and leave Blackbox running.")
	case Empty:
		verdict.Title, verdict.Text = "The test checked nothing", "All stages were skipped, so nothing is known about stability. The reason is below."
	default:
		verdict.Title, verdict.Text = "Test stopped", "This says nothing certain about stability."
		if done := r.checked(); len(done) > 0 {
			verdict.Text = "These stages finished without errors: " + strings.Join(done, ", ") + "."
		}
	}
	return verdict
}

func (r Result) title(id string) string {
	for _, phase := range r.Phases {
		if phase.ID == id {
			return phase.Title
		}
	}
	return id
}

func decimal(value float64, digits int) string {
	return strconv.FormatFloat(value, 'f', digits, 64)
}

// thousands separates thousands with a hard space.
func thousands(value int64) string {
	text := strconv.FormatInt(value, 10)
	for at := len(text) - 3; at > 0; at -= 3 {
		text = text[:at] + "\u00a0" + text[at:]
	}
	return text
}

func spell(length time.Duration) string {
	seconds := max(0, int(length.Seconds()))
	if seconds < 60 {
		return fmt.Sprintf("%d s", seconds)
	}
	return fmt.Sprintf("%d min %d s", seconds/60, seconds%60)
}

// Bad says whether the result points to instability.
func (r Result) Bad() bool { return r.Outcome == Failed || r.Outcome == Crashed }
