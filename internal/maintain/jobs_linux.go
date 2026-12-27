package maintain

import "os"

func jobs() []Job {
	all := []Job{
		{ID: "trim", Kind: Tidy, Title: "TRIM na wszystkich SSD", Took: "zwykle poniżej minuty", Tool: "fstrim --all",
			Note:    "Mówi dyskom, które miejsca są wolne. Jeśli fstrim.timer jest włączony, dzieje się to samo raz w tygodniu.",
			program: "/usr/sbin/fstrim", arguments: []string{"--all", "--verbose"}},
		{ID: "journal", Kind: Tidy, Title: "Zmniejsz dziennik systemu", Took: "chwilę", Tool: "journalctl --vacuum-size=300M",
			Note:    "Usuwa najstarsze wpisy, aż zostanie 300 MB. Blackbox nie zobaczy wtedy starych błędów, których jeszcze nie przeczytał.",
			program: "/usr/bin/journalctl", arguments: []string{"--vacuum-size=300M"}},
		{ID: "dns", Kind: Tidy, Title: "Wyczyść pamięć DNS", Took: "chwilę", Tool: "resolvectl flush-caches",
			Note:    "Pomaga, gdy jedna strona nie działa, a na telefonie w tej samej sieci działa. Internetu nie przyspiesza.",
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
