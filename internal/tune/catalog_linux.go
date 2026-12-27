package tune

import (
	"errors"
	"os/exec"
	"strings"

	"blackbox/internal/run"
)

// catalog is short on Linux, because distributions have most sensible settings right away.
var catalog = func() []tweak {
	tweaks := []tweak{
		service("fstrim.timer", "TRIM once a week", "Tells the SSD which areas are free. It keeps the disk from slowing down with age.", Real),
	}
	if plans := powerOptions(); len(plans) > 0 {
		tweaks = append(tweaks, tweak{
			Item: Item{ID: "power", Group: "Power", Title: "Power profile", Effect: Real, Options: plans,
				Note: "Performance lets the CPU hold high clocks for longer. Power saver saves the battery.",
				Cost: "A faster profile means more heat, noise and shorter battery life."},
			read:  func() (string, error) { return output("powerprofilesctl", "get") },
			write: func(value string) error { return command("powerprofilesctl", "set", value) },
		})
	}
	if _, err := exec.LookPath("balooctl6"); err == nil {
		tweaks = append(tweaks, tweak{
			Item: Item{ID: "baloo", Group: "Background", Title: "File indexing in KDE", Effect: Small, Options: onOff("On", "Off"),
				Note: "Baloo reads files in the background so that search in Dolphin and KRunner is fast.", Cost: "Without it, searching files by content doesn't work."},
			read: func() (string, error) {
				text, err := output("kreadconfig6", "--file", "baloofilerc", "--group", "Basic Settings", "--key", "Indexing-Enabled", "--default", "true")
				return map[bool]string{true: "on", false: "off"}[text != "false"], err
			},
			write: func(value string) error {
				return command("balooctl6", map[string]string{"on": "enable", "off": "disable"}[value])
			},
		})
	}
	return tweaks
}

func powerOptions() []Option {
	text, err := output("powerprofilesctl", "list")
	if err != nil {
		return nil
	}
	var options []Option
	for _, known := range []Option{{"power-saver", "Power saver"}, {"balanced", "Balanced"}, {"performance", "Performance"}} {
		if strings.Contains(text, known.Value+":") {
			options = append(options, known)
		}
	}
	return options
}

func service(unit, title, note string, effect Effect) tweak {
	return tweak{
		Item: Item{ID: "unit-" + strings.TrimSuffix(unit, ".timer"), Group: "Disk", Title: title, Note: note, Effect: effect, Options: onOff("On", "Off"), Suggested: "on", Admin: true},
		read: func() (string, error) {
			text, _ := output("systemctl", "is-enabled", unit)
			switch text {
			case "enabled":
				return "on", nil
			case "disabled":
				return "off", nil
			}
			return "", errors.New("there is no such service")
		},
		write: func(value string) error {
			return command("/usr/bin/systemctl", map[string]string{"on": "enable", "off": "disable"}[value], "--now", unit)
		},
	}
}

func output(name string, arguments ...string) (string, error) {
	text, err := run.Output(name, arguments...)
	return strings.TrimSpace(string(text)), err
}

func command(name string, arguments ...string) error {
	_, err := run.Output(name, arguments...)
	return err
}

// Changing the profile during a game works on Linux through power-profiles-daemon.
func ActivePlan() string { text, _ := output("powerprofilesctl", "get"); return text }

func SetPlan(plan string) error { return command("powerprofilesctl", "set", plan) }

func FastPlan() string { return "performance" }
