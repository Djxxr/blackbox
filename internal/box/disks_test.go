package box

import (
	"testing"

	"blackbox/internal/deep"
	"blackbox/internal/disks"
)

func TestWindowsFillsSilentDisk(t *testing.T) {
	hours, other := int64(57000), int64(5)
	report := deep.Report{
		Health: []disks.Health{{Name: "WDC WD10EZEX-75M2NA0", Reason: "the disk rejected the command"}, {Name: "Goodram", Hours: &other}, {Name: "Stubborn", Reason: "the disk rejected the command"}},
		Disks:  []deep.Disk{{Name: "WDC WD10EZEX-75M2NA0", Healthy: true, Status: "Healthy", Hours: &hours}, {Name: "Goodram", Healthy: true, Hours: &hours}},
	}
	got := deepHealth(report)
	if len(got) != 3 || got[0].Hours == nil || *got[0].Hours != hours || got[0].Reason != "" || *got[1].Hours != other || got[2].Reason == "" {
		t.Fatalf("%+v", got)
	}
}

func TestDiskReadingKeepsOldDumps(t *testing.T) {
	report := deep.Report{Read: []deep.Source{deep.Smart}}
	report.Keep(deep.Report{Read: []deep.Source{deep.Smart, deep.Dumps}, Dumps: []deep.Dump{{}}, Disks: []deep.Disk{{}}})
	if len(report.Dumps) != 1 || len(report.Disks) != 0 || len(report.Read) != 2 {
		t.Fatalf("%+v", report)
	}
}
