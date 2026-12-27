package tune

import (
	"errors"
	"os/exec"
	"strings"

	"blackbox/internal/run"
)

// catalog na Linuksie jest krótki, bo większość rozsądnych ustawień dystrybucje mają od razu.
var catalog = func() []tweak {
	tweaks := []tweak{
		service("fstrim.timer", "TRIM raz w tygodniu", "Mówi dyskowi SSD, które miejsca są wolne. Dzięki temu nie zwalnia z wiekiem.", Real),
	}
	if plans := powerOptions(); len(plans) > 0 {
		tweaks = append(tweaks, tweak{
			Item: Item{ID: "power", Group: "Zasilanie", Title: "Profil zasilania", Effect: Real, Options: plans,
				Note: "Performance pozwala CPU dłużej trzymać wysokie zegary. Power saver oszczędza baterię.",
				Cost: "Szybszy profil to więcej ciepła, hałasu i krótsza praca na baterii."},
			read:  func() (string, error) { return output("powerprofilesctl", "get") },
			write: func(value string) error { return command("powerprofilesctl", "set", value) },
		})
	}
	if _, err := exec.LookPath("balooctl6"); err == nil {
		tweaks = append(tweaks, tweak{
			Item: Item{ID: "baloo", Group: "Tło", Title: "Indeksowanie plików w KDE", Effect: Small, Options: onOff("Włączone", "Wyłączone"),
				Note: "Baloo czyta pliki w tle, żeby wyszukiwanie w Dolphinie i KRunnerze było szybkie.", Cost: "Bez niego szukanie plików po treści nie działa."},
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
		Item: Item{ID: "unit-" + strings.TrimSuffix(unit, ".timer"), Group: "Dysk", Title: title, Note: note, Effect: effect, Options: onOff("Włączony", "Wyłączony"), Suggested: "on", Admin: true},
		read: func() (string, error) {
			text, _ := output("systemctl", "is-enabled", unit)
			switch text {
			case "enabled":
				return "on", nil
			case "disabled":
				return "off", nil
			}
			return "", errors.New("nie ma takiej usługi")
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

// Zmiana profilu na czas gry działa na Linuksie przez power-profiles-daemon.
func ActivePlan() string { text, _ := output("powerprofilesctl", "get"); return text }

func SetPlan(plan string) error { return command("powerprofilesctl", "set", plan) }

func FastPlan() string { return "performance" }
