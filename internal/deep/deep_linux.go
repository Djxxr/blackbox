package deep

import (
	"encoding/json"
	"errors"
	"os/exec"
	"time"

	"blackbox/internal/run"
)

func readDisks(report *Report) error {
	if _, err := exec.LookPath("smartctl"); err != nil {
		return errors.New("the smartctl program from the smartmontools package is missing")
	}
	output, _ := run.Output("smartctl", "--scan", "-j")
	var found struct {
		Devices []struct{ Name string }
	}
	if err := json.Unmarshal(output, &found); err != nil {
		return err
	}
	for _, device := range found.Devices {
		// The exit code of smartctl also tells about the state of the disk, so by itself it isn't an error.
		output, _ := run.Output("smartctl", "-j", "-a", device.Name)
		if disk, ok := parseSmartctl(output); ok {
			report.Disks = append(report.Disks, disk)
		}
	}
	if len(report.Disks) == 0 {
		return errors.New("no disk returned SMART data")
	}
	return nil
}

func parseSmartctl(output []byte) (Disk, bool) {
	var row struct {
		Model    string `json:"model_name"`
		Rotation *int64 `json:"rotation_rate"`
		Status   *struct {
			Passed bool `json:"passed"`
		} `json:"smart_status"`
		Temperature *struct {
			Current int64 `json:"current"`
		} `json:"temperature"`
		Power *struct {
			Hours int64 `json:"hours"`
		} `json:"power_on_time"`
		NVMe *struct {
			Used   int64 `json:"percentage_used"`
			Errors int64 `json:"media_errors"`
		} `json:"nvme_smart_health_information_log"`
	}
	if json.Unmarshal(output, &row) != nil || row.Status == nil {
		return Disk{}, false
	}
	disk := Disk{Name: row.Model, Healthy: row.Status.Passed, Status: "OK", Media: "SSD"}
	if !row.Status.Passed {
		disk.Status = "FAILED"
	}
	if row.Rotation != nil && *row.Rotation > 0 {
		disk.Media = "HDD"
	}
	if row.Temperature != nil {
		disk.Temperature = &row.Temperature.Current
	}
	if row.Power != nil {
		disk.Hours = &row.Power.Hours
	}
	if row.NVMe != nil {
		disk.Wear, disk.Errors = &row.NVMe.Used, &row.NVMe.Errors
	}
	return disk, true
}

// readDumps has nothing to read on Linux: program crashes are in the journal, and the kernel leaves no minidumps.
func readDumps(*Report) error { return nil }

func readBoots(report *Report) error {
	summary, err := run.Output("systemd-analyze")
	if err != nil {
		return errors.New("systemd-analyze didn't report the boot time")
	}
	blame, _ := run.Output("systemd-analyze", "blame", "--no-pager")
	if boot, ok := parseSystemd(string(summary), string(blame), time.Now()); ok {
		report.Boots = append(report.Boots, boot)
	}
	return nil
}
