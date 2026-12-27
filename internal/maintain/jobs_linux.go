package maintain

import "os"

func jobs() []Job {
	all := []Job{
		{ID: "trim", Kind: Tidy, Title: "TRIM on all SSDs", Took: "usually under a minute", Tool: "fstrim --all",
			Note:    "Tells disks which areas are free. If fstrim.timer is on, the same happens once a week.",
			program: "/usr/sbin/fstrim", arguments: []string{"--all", "--verbose"}},
		{ID: "journal", Kind: Tidy, Title: "Shrink the system log", Took: "a moment", Tool: "journalctl --vacuum-size=300M",
			Note:    "Deletes the oldest entries until 300 MB is left. Blackbox won't see old errors it hasn't read yet.",
			program: "/usr/bin/journalctl", arguments: []string{"--vacuum-size=300M"}},
		{ID: "dns", Kind: Tidy, Title: "Clear the DNS cache", Took: "a moment", Tool: "resolvectl flush-caches",
			Note:    "Helps when one website doesn't work here but works on a phone on the same network. It doesn't speed up the internet.",
			program: "/usr/bin/resolvectl", arguments: []string{"flush-caches"}},
	}
	var present []Job
	for _, job := range all {
		if _, err := os.Stat(job.program); err == nil {
			present = append(present, job)
		}
	}
	return present
}
