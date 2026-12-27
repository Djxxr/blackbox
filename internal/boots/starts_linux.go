package boots

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/run"
)

// Starts gives the current start. Earlier ones are known only from when Blackbox was running then, because systemd remembers just one.
func Starts(from time.Time) ([]Start, error) {
	booted := booted()
	if booted == 0 || booted < from.UnixMilli() {
		return nil, nil
	}
	start := Start{At: booted, Kind: Full}
	output, err := run.Output("systemctl", "show", fmt.Sprintf("user@%d.service", os.Getuid()), "--property=ActiveEnterTimestampMonotonic", "--value")
	if err != nil {
		return []Start{start}, nil
	}
	if since, err := strconv.ParseInt(strings.TrimSpace(string(output)), 10, 64); err == nil && since > 0 {
		start.SignIn = booted + since/1000
	}
	return []Start{start}, nil
}

func booted() int64 {
	file, err := os.Open("/proc/stat")
	if err != nil {
		return 0
	}
	defer file.Close()
	for lines := bufio.NewScanner(file); lines.Scan(); {
		if text, ok := strings.CutPrefix(lines.Text(), "btime "); ok {
			seconds, _ := strconv.ParseInt(text, 10, 64)
			return seconds * 1000
		}
	}
	return 0
}

// Now asks systemd about the current start. It answers only when the start is over.
func Now(start Start) (deep.BootRun, bool) {
	report := deep.Collect([]deep.Source{deep.Boot})
	if len(report.Boots) == 0 {
		return deep.BootRun{}, false
	}
	one := report.Boots[0]
	one.Time = time.UnixMilli(start.At)
	return one, true
}
