package tune

import (
	"os"
	"strconv"
	"strings"
	"time"
)

func Gather() Facts {
	var facts Facts
	content, _ := os.ReadFile("/proc/uptime")
	if first, _, found := strings.Cut(string(content), " "); found {
		seconds, _ := strconv.ParseFloat(first, 64)
		facts.Uptime = time.Duration(seconds) * time.Second
	}
	_, err := os.Stat("/run/reboot-required")
	facts.RestartPending = err == nil
	return facts
}

func SystemScreens() []string { return nil }
