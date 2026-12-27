package tune

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Gather czyta fakty o systemie. Na Linuksie bez administratora widać tylko część z nich.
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

// SystemScreens to ekrany systemu, do których wolno prowadzić z okna. Na Linuksie każdy pulpit ma własne.
func SystemScreens() []string { return nil }
