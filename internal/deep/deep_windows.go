package deep

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"blackbox/internal/disks"
	"blackbox/internal/run"
)

const (
	mostDumps   = 10
	largestDump = 16 << 20 // a minidump is usually under 5 MB, a larger one is a full memory dump
	diskScript  = `$env:PSModulePath = "$PSHOME\Modules"
[Console]::OutputEncoding = [Text.Encoding]::UTF8
Get-PhysicalDisk | ForEach-Object {
	$c = $_ | Get-StorageReliabilityCounter
	[pscustomobject]@{ Name = $_.FriendlyName; Media = "$($_.MediaType)"; Status = "$($_.HealthStatus)"
		Wear = $c.Wear; Temperature = $c.Temperature; Hours = $c.PowerOnHours
		Read = $c.ReadErrorsUncorrected; Write = $c.WriteErrorsUncorrected }
} | ConvertTo-Json -Compress`
)

var getWindowsDirectory = syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemWindowsDirectoryW")

// windowsPath asks the system for the folder, not the environment variables. Any program of the user can set those,
// and a process with administrator rights can't trust them. For the same reason the script below sets
// the place PowerShell takes modules from by itself.
func windowsPath(parts ...string) string {
	var buffer [syscall.MAX_PATH]uint16
	size, _, _ := getWindowsDirectory.Call(uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	return filepath.Join(append([]string{syscall.UTF16ToString(buffer[:min(int(size), len(buffer))])}, parts...)...)
}

func readDisks(report *Report) error {
	report.Health, _ = disks.ReadAsAdmin()
	// A full path, because the process has administrator rights and can't run a planted program.
	output, err := run.Output(windowsPath("System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
		"-NoProfile", "-NonInteractive", "-Command", diskScript)
	if err != nil {
		return fmt.Errorf("Windows didn't return SMART data: %w", err)
	}
	disks, err := parseDisks(output)
	report.Disks = append(report.Disks, disks...)
	return err
}

func parseDisks(output []byte) ([]Disk, error) {
	output = bytes.TrimSpace(bytes.TrimPrefix(output, []byte("\xef\xbb\xbf")))
	if len(output) == 0 {
		return nil, errors.New("no disk returned SMART data")
	}
	if output[0] == '{' { // PowerShell returns a single disk without a list
		output = append(append([]byte{'['}, output...), ']')
	}
	var rows []struct {
		Name, Media, Status      string
		Wear, Temperature, Hours *int64
		Read, Write              *int64
	}
	if err := json.Unmarshal(output, &rows); err != nil {
		return nil, err
	}
	var disks []Disk
	for _, row := range rows {
		disk := Disk{Name: strings.TrimSpace(row.Name), Media: row.Media, Status: row.Status, Healthy: row.Status == "Healthy", Wear: row.Wear, Hours: row.Hours}
		if row.Temperature != nil && *row.Temperature > 0 { // zero means no sensor here
			disk.Temperature = row.Temperature
		}
		if row.Read != nil || row.Write != nil {
			var total int64
			for _, value := range []*int64{row.Read, row.Write} {
				if value != nil {
					total += *value
				}
			}
			disk.Errors = &total
		}
		disks = append(disks, disk)
	}
	return disks, nil
}

func readDumps(report *Report) error {
	directory := windowsPath("Minidump")
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil // Windows hasn't written any yet
	}
	if err != nil {
		return err
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(b.Name(), a.Name()) })
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > largestDump || !strings.EqualFold(filepath.Ext(entry.Name()), ".dmp") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			return err
		}
		dump, err := parseDump(entry.Name(), data)
		if err != nil {
			continue
		}
		if report.Dumps = append(report.Dumps, dump); len(report.Dumps) == mostDumps {
			break
		}
	}
	return nil
}

func readBoots(report *Report) error {
	boots, err := BootLog()
	report.Boots = append(report.Boots, boots...)
	return err
}

// BootLog reads what Windows wrote about its starts. Only the administrator and system services can see it.
func BootLog() ([]BootRun, error) {
	output, err := run.Output(windowsPath("System32", "wevtutil.exe"), "qe", "Microsoft-Windows-Diagnostics-Performance/Operational",
		"/q:*[System[(EventID >= 100 and EventID <= 110)]]", "/f:xml", "/rd:true", "/c:1500", "/uni:true")
	if err != nil && len(output) == 0 {
		return nil, fmt.Errorf("Windows didn't return the boot log: %w", err)
	}
	return parseBoots(output), nil
}
