package graphics

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	vendorNVIDIA, vendorAMD, vendorIntel = "0x10de", "0x1002", "0x8086"
	smallMemory                          = 1 << 30
)

// Portable mówi, czy komputer ma baterię.
var Portable = sync.OnceValue(func() bool {
	batteries, _ := filepath.Glob("/sys/class/power_supply/BAT*")
	return len(batteries) > 0
})

var listed = sync.OnceValue(func() []Card { return find("/sys/bus/pci/devices") })

// find szuka kart wśród urządzeń PCI. Dzięki temu widać także NVIDIĘ, której sterownik nie zawsze pokazuje się w /sys/class/drm.
func find(root string) []Card {
	devices, _ := filepath.Glob(root + "/*")
	var cards []Card
	for _, device := range devices {
		if class := text(device + "/class"); !strings.HasPrefix(class, "0x0300") && !strings.HasPrefix(class, "0x0302") && !strings.HasPrefix(class, "0x0380") {
			continue
		}
		if driver, err := os.Readlink(device + "/driver"); err == nil && strings.HasPrefix(filepath.Base(driver), "vfio") {
			continue // oddana maszynie wirtualnej
		}
		vendor := text(device + "/vendor")
		memory, _ := strconv.ParseUint(text(device+"/mem_info_vram_total"), 10, 64)
		card := Card{Name: nameOf(device, vendor), Memory: memory, id: device}
		switch vendor {
		case vendorNVIDIA:
		case vendorAMD:
			// Tylko układy połączone z procesorem mierzą napięcie jego mostka północnego.
			labels, _ := filepath.Glob(device + "/hwmon/hwmon*/in*_label")
			for _, label := range labels {
				card.Inside = card.Inside || text(label) == "vddnb"
			}
			card.Inside = card.Inside || Inside(card.Name) || memory > 0 && memory < smallMemory
		case vendorIntel:
			card.Inside = strings.HasSuffix(device, ":00:02.0")
		default:
			continue
		}
		cards = append(cards, card)
	}
	return strongest(cards)
}

func text(path string) string {
	content, _ := os.ReadFile(path)
	return strings.TrimSpace(string(content))
}

func nameOf(device, vendor string) string {
	if vendor == vendorNVIDIA {
		file, err := os.Open("/proc/driver/nvidia/gpus/" + filepath.Base(device) + "/information")
		if err == nil {
			defer file.Close()
			for lines := bufio.NewScanner(file); lines.Scan(); {
				if model, found := strings.CutPrefix(lines.Text(), "Model:"); found && !strings.Contains(model, "Unknown") {
					return strings.TrimSpace(model)
				}
			}
		}
	}
	maker := map[string]string{vendorNVIDIA: "NVIDIA", vendorAMD: "AMD", vendorIntel: "Intel"}[vendor]
	for _, path := range []string{"/usr/share/hwdata/pci.ids", "/usr/share/misc/pci.ids", "/usr/share/pci.ids"} {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		defer file.Close()
		if name := lookUp(bufio.NewScanner(file), strings.TrimPrefix(vendor, "0x"), strings.TrimPrefix(text(device+"/device"), "0x")); name != "" {
			return maker + " " + strings.TrimPrefix(name, maker+" ")
		}
	}
	return maker + " GPU"
}

// lookUp czyta spis urządzeń PCI. Nazwa handlowa stoi w nim w nawiasie: „Navi 23 [Radeon RX 6600]”.
func lookUp(lines *bufio.Scanner, vendor, device string) string {
	within := false
	for lines.Scan() {
		line := lines.Text()
		switch {
		case line == "" || line[0] == '#' || strings.HasPrefix(line, "\t\t"):
		case line[0] != '\t':
			if within {
				return ""
			}
			within = strings.HasPrefix(line, vendor)
		case within && strings.HasPrefix(line[1:], device):
			name := strings.TrimSpace(line[1+len(device):])
			if _, brand, found := strings.Cut(name, "["); found {
				name, _, _ = strings.Cut(brand, "]")
			}
			return name
		}
	}
	return ""
}

// Reader mierzy główną kartę.
type Reader struct{}

func NewReader() *Reader { return &Reader{} }

// Own mówi, czy czujniki z tego katalogu hwmon należą do głównej karty.
func Own(chip string) bool {
	cards := Cards()
	if len(cards) == 0 {
		return true
	}
	device, err := filepath.EvalSymlinks(chip + "/device")
	if err != nil {
		return true
	}
	main, err := filepath.EvalSymlinks(cards[0].id)
	return err != nil || device == main
}

// NVIDIA mówi, czy główną kartę mierzy sterownik NVIDII, a nie jądro.
func NVIDIA() bool {
	cards := Cards()
	return len(cards) > 0 && nvidia(cards[0].Name)
}

// Read zwraca stan głównej karty. Gdy nie da się go odczytać, mówi to wprost, a nie podstawia innej karty.
func (*Reader) Read(bool) (State, bool) {
	cards := Cards()
	if len(cards) == 0 {
		return State{}, false
	}
	card := cards[0]
	if text(card.id+"/power/runtime_status") == "suspended" {
		return State{}, true // śpi, więc nic nie robi, a pytanie by ją obudziło
	}
	if nvidia(card.Name) {
		return smi.read(filepath.Base(card.id))
	}
	busy, err := strconv.ParseFloat(text(card.id+"/gpu_busy_percent"), 64)
	if err != nil {
		return State{}, false
	}
	state := State{Load: busy}
	if sensors, _ := filepath.Glob(card.id + "/hwmon/hwmon*/temp1_input"); len(sensors) > 0 {
		degrees, _ := strconv.ParseFloat(text(sensors[0]), 64)
		state.Temperature = degrees / 1000
	}
	return state, true
}
