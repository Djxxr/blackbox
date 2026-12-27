package meter

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"blackbox/internal/graphics"
	"blackbox/internal/record"
)

// Volumes zwraca partycje z plikami, od systemowej. Podwoluminy btrfs to wciąż jedna partycja.
func Volumes() []Volume {
	var volumes []Volume
	seen := map[string]bool{}
	for line := range strings.Lines(text("/proc/mounts")) {
		fields := strings.Fields(line)
		if len(fields) < 4 || strings.HasPrefix(fields[3], "ro") || // obrazy tylko do odczytu są zawsze pełne
			!strings.HasPrefix(fields[0], "/dev/") || strings.HasPrefix(fields[0], "/dev/loop") ||
			strings.HasPrefix(fields[1], "/boot") || strings.HasPrefix(fields[1], "/efi") || seen[fields[0]] && fields[1] != "/" {
			continue
		}
		path := strings.ReplaceAll(fields[1], `\040`, " ")
		var disk syscall.Statfs_t
		if syscall.Statfs(path, &disk) != nil || disk.Blocks == 0 {
			continue
		}
		volume := Volume{Name: path, Free: disk.Bavail * uint64(disk.Bsize), Total: disk.Blocks * uint64(disk.Bsize)}
		if path == "/" {
			volumes = slices.DeleteFunc(volumes, func(v Volume) bool { return v.Total == volume.Total && v.Free == volume.Free })
			volumes = append([]Volume{volume}, volumes...)
		} else {
			volumes = append(volumes, volume)
		}
		seen[fields[0]] = true
	}
	return volumes
}

type source struct {
	page     uint64
	programs bool // tylko programy
	card     *graphics.Reader
}

// programsOnly to źródło dla listy programów: bez dysków, sieci i karty graficznej.
func programsOnly() *source { return &source{page: uint64(os.Getpagesize()), programs: true} }

func newSource() *source { return &source{page: uint64(os.Getpagesize()), card: graphics.NewReader()} }

func (s *source) read() (reading, error) {
	result := reading{gpu: record.NoGPU, diskBusy: map[string]uint64{}, processes: map[processID]process{}}
	stat, err := os.ReadFile("/proc/stat")
	if err != nil {
		return result, err
	}
	line, _, _ := strings.Cut(string(stat), "\n")
	fields := strings.Fields(line)
	if len(fields) < 9 {
		return result, fmt.Errorf("/proc/stat: nieznany format")
	}
	for i, field := range fields[1:9] { // guest jest już wliczony w user
		value := number(field)
		result.total += value
		if i != 3 && i != 4 { // idle, iowait
			result.busy += value
		}
	}
	s.processes(&result)
	if s.programs {
		return result, nil
	}
	s.memory(&result)
	s.disks(&result)
	s.network(&result)
	s.graphics(&result)
	return result, nil
}

func (*source) memory(result *reading) {
	var available uint64
	for line := range strings.Lines(text("/proc/meminfo")) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			result.memTotal = number(fields[1])
		case "MemAvailable:":
			available = number(fields[1])
		}
	}
	result.memUsed = grown(available, result.memTotal)
}

func (*source) disks(result *reading) {
	for line := range strings.Lines(text("/proc/diskstats")) {
		fields := strings.Fields(line)
		if len(fields) < 13 {
			continue
		}
		// Tylko całe, prawdziwe dyski: partycje i urządzenia wirtualne powtarzałyby ten sam ruch.
		if _, err := os.Stat("/sys/block/" + fields[2] + "/device"); err == nil {
			result.diskBusy[fields[2]] = number(fields[12])
		}
	}
}

func (*source) network(result *reading) {
	for line := range strings.Lines(text("/proc/net/dev")) {
		name, counters, found := strings.Cut(strings.TrimSpace(line), ":")
		fields := strings.Fields(counters)
		if !found || len(fields) < 9 {
			continue
		}
		// VPN i mosty przenoszą to, co i tak przechodzi przez prawdziwą kartę.
		if _, err := os.Stat("/sys/class/net/" + name + "/device"); err == nil {
			result.netIn += number(fields[0])
			result.netOut += number(fields[8])
		}
	}
}

// graphics pyta tylko o główną kartę. Zajętość wbudowanej obok niej niczego by nie mówiła.
func (s *source) graphics(result *reading) {
	if state, ok := s.card.Read(false); ok {
		result.gpu = uint16(math.Round(state.Load * 10))
		result.gpuTemp = uint8(min(state.Temperature, 255))
	}
}

func (s *source) processes(result *reading) {
	entries, _ := os.ReadDir("/proc")
	for _, entry := range entries {
		pid, err := strconv.ParseUint(entry.Name(), 10, 32)
		if err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if err != nil {
			continue // proces zdążył się skończyć
		}
		// Nazwa jest w nawiasach i może sama zawierać nawiasy oraz spacje.
		opening, closing := bytes.IndexByte(stat, '('), bytes.LastIndexByte(stat, ')')
		if opening < 0 || closing < opening {
			continue
		}
		fields := strings.Fields(string(stat[closing+1:]))
		if len(fields) < 22 {
			continue
		}
		var io uint64
		for line := range strings.Lines(text("/proc/" + entry.Name() + "/io")) { // cudze procesy są niedostępne
			if key, value, found := strings.Cut(line, ": "); found && (key == "read_bytes" || key == "write_bytes") {
				io += number(strings.TrimSpace(value))
			}
		}
		result.processes[processID{uint32(pid), number(fields[19])}] = process{
			name: string(stat[opening+1 : closing]),
			cpu:  number(fields[11]) + number(fields[12]),
			mem:  number(fields[21]) * s.page,
			io:   io,
		}
	}
}

func text(path string) string {
	content, _ := os.ReadFile(path)
	return string(content)
}

func number(text string) uint64 {
	value, _ := strconv.ParseUint(text, 10, 64)
	return value
}
