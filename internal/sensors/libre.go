package sensors

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	libreAddress = "http://127.0.0.1:8085/data.json" // zwykły port serwera w LibreHardwareMonitor
	libreWait    = 1500 * time.Millisecond
	libreMost    = 4 << 20
	deepest      = 12
)

// Klient bez pośredników i przekierowań: pytanie nie może wyjść poza ten komputer.
var loopback = http.Client{
	Timeout:       libreWait,
	Transport:     &http.Transport{Proxy: nil, MaxIdleConns: 1, IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func libre(address string) []Reading {
	response, err := loopback.Get(address)
	if err != nil {
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil
	}
	var tree node
	if json.NewDecoder(io.LimitReader(response.Body, libreMost)).Decode(&tree) != nil {
		return nil
	}
	return tree.readings("", "", 0)
}

type node struct {
	Text       string
	Type       string
	Value      string
	RawValue   json.RawMessage
	SensorId   string
	HardwareId string
	Children   []node
}

var libreKinds = map[string]Kind{
	"Temperature": Temperature, "Voltage": Voltage, "Fan": Fan, "Control": Speed, "Power": Power, "Clock": Clock,
}

// readings schodzi w głąb drzewa. Nazwa urządzenia pochodzi od najbliższego węzła, który nim jest.
func (n node) readings(device, id string, depth int) []Reading {
	if depth > deepest {
		return nil
	}
	if n.HardwareId != "" {
		device, id = n.Text, n.HardwareId
	}
	var result []Reading
	if kind, known := libreKinds[n.Type]; known && n.SensorId != "" {
		if value, ok := n.number(); ok {
			if id == "" {
				id = n.SensorId // starsze wersje nie podawały HardwareId
			}
			part := librePart(id)
			// Wentylatory płyty i procesora podłącza się do płyty, więc zostają przy niej.
			result = append(result, Reading{kind, part, device, n.Text, value})
		}
	}
	for _, child := range n.Children {
		result = append(result, child.readings(device, id, depth+1)...)
	}
	return result
}

func librePart(id string) Part {
	for prefix, part := range map[string]Part{
		"/amdcpu": CPU, "/intelcpu": CPU, "/genericcpu": CPU, "/gpu": GPU, "/atigpu": GPU, "/nvidiagpu": GPU, "/intelgpu": GPU,
		"/ram": RAM, "/memory": RAM, "/dimm": RAM, "/vram": RAM, "/nvme": Disk, "/hdd": Disk, "/ssd": Disk, "/ata": Disk, "/battery": Battery,
	} {
		if strings.HasPrefix(strings.ToLower(id), prefix) {
			return part
		}
	}
	return Board
}

var written = regexp.MustCompile(`-?\d+(?:[.,]\d+)?`)

// number woli wartość surową, a ze starszych wersji czyta napis w rodzaju „54,0 °C”.
func (n node) number() (float64, bool) {
	var value float64
	if json.Unmarshal(n.RawValue, &value) == nil && len(n.RawValue) > 0 && string(n.RawValue) != "null" {
		return value, true
	}
	text := strings.NewReplacer("\u00a0", "", " ", "").Replace(n.Value)
	value, err := strconv.ParseFloat(strings.Replace(written.FindString(text), ",", ".", 1), 64)
	return value, err == nil
}
