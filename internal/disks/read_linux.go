package disks

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Read gives only the disks themselves on Linux, without SMART: the kernel doesn't give it to a standard account. The state comes from Deep scan through smartctl.
func Read() ([]Health, error) {
	disks := []Health{}
	blocks, _ := filepath.Glob("/sys/block/*")
	for _, block := range blocks {
		name := text(block + "/device/model")
		if name == "" || strings.HasPrefix(filepath.Base(block), "loop") || text(block+"/removable") == "1" {
			continue
		}
		disk := Health{Name: name, Kind: "SSD"}
		if strings.HasPrefix(filepath.Base(block), "nvme") {
			disk.Kind = "NVMe"
		} else if text(block+"/queue/rotational") == "1" {
			disk.Kind = "HDD"
		}
		sectors, _ := strconv.ParseInt(text(block+"/size"), 10, 64)
		disk.Size = sectors * 512
		disks = append(disks, disk)
	}
	if len(disks) == 0 {
		return disks, nil
	}
	return disks, errNoAccess
}

func text(path string) string {
	content, _ := os.ReadFile(path)
	return strings.TrimSpace(string(content))
}

func ReadAsAdmin() ([]Health, error) { return Read() }
