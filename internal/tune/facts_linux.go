package tune

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Gather reads facts about the system. On Linux without an administrator only some of them are visible.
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

// SystemScreens is the system screens the window may lead to. On Linux every desktop has its own.
func SystemScreens() []string { return nil }
