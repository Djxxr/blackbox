package sensors

import (
	"encoding/binary"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

const libreTree = `{"id":0,"Text":"Sensor","Children":[{"id":1,"Text":"DESKTOP","Children":[
 {"Text":"MSI B550","HardwareId":"/motherboard","Children":[{"Text":"Nuvoton NCT6797D","HardwareId":"/lpc/nct6797d/0","Children":[
   {"Text":"Voltages","Children":[
     {"Text":"+12V","SensorId":"/lpc/nct6797d/0/voltage/1","Type":"Voltage","Value":"12,096 V","RawValue":12.096},
     {"Text":"Vcore","SensorId":"/lpc/nct6797d/0/voltage/0","Type":"Voltage","Value":"1,312 V"},
     {"Text":"Voltage #9","SensorId":"/lpc/nct6797d/0/voltage/9","Type":"Voltage","RawValue":0}]},
   {"Text":"Fans","Children":[{"Text":"Fan #1","SensorId":"/lpc/nct6797d/0/fan/0","Type":"Fan","RawValue":1042.4}]}]}]},
 {"Text":"AMD Ryzen 7 5800X","HardwareId":"/amdcpu/0","Children":[
   {"Text":"Temperatures","Children":[{"Text":"Core (Tctl/Tdie)","SensorId":"/amdcpu/0/temperature/2","Type":"Temperature","Value":"54,3 °C","RawValue":54.25}]},
   {"Text":"Clocks","Children":[{"Text":"Core #1","SensorId":"/amdcpu/0/clock/3","Type":"Clock","RawValue":4600}]},
   {"Text":"Load","Children":[{"Text":"CPU Total","SensorId":"/amdcpu/0/load/0","Type":"Load","RawValue":12}]}]},
 {"Text":"Samsung SSD","HardwareId":"/nvme/0","Children":[
   {"Text":"Temperature","SensorId":"/nvme/0/temperature/0","Type":"Temperature","RawValue":41},
   {"Text":"Critical Temperature","SensorId":"/nvme/0/temperature/9","Type":"Temperature","RawValue":85}]},
 {"Text":"NVIDIA GeForce","HardwareId":"/gpu-nvidia/0","Children":[
   {"Text":"GPU Core","SensorId":"/gpu-nvidia/0/temperature/0","Type":"Temperature","RawValue":60},
   {"Text":"GPU Hot Spot","SensorId":"/gpu-nvidia/0/temperature/2","Type":"Temperature","RawValue":71}]}]}]}`

func find(readings []Reading, name string) (Reading, bool) {
	i := slices.IndexFunc(readings, func(r Reading) bool { return r.Name == name })
	if i < 0 {
		return Reading{}, false
	}
	return readings[i], true
}

func TestLibreHardwareMonitorIsUnderstood(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(libreTree)) }))
	defer server.Close()
	got := merge([]Reading{{Temperature, GPU, "GeForce", "GPU", 61}}, libre(server.URL))
	for name, want := range map[string]Reading{
		"+12V":             {Voltage, Board, "Nuvoton NCT6797D", "+12V", 12.096},
		"Vcore":            {Voltage, Board, "Nuvoton NCT6797D", "Vcore", 1.312},
		"Core (Tctl/Tdie)": {Temperature, CPU, "AMD Ryzen 7 5800X", "Core (Tctl/Tdie)", 54.25},
		"Temperature":      {Temperature, Disk, "Samsung SSD", "Temperature", 41},
		"GPU Hot Spot":     {Temperature, GPU, "NVIDIA GeForce", "GPU Hot Spot", 71},
		"GPU":              {Temperature, GPU, "GeForce", "GPU", 61},
	} {
		if reading, ok := find(got, name); !ok || reading != want {
			t.Errorf("%s: %+v", name, reading)
		}
	}
	for _, name := range []string{"Critical Temperature", "Voltage #9", "Core #1", "CPU Total", "GPU Core"} {
		if reading, ok := find(got, name); ok {
			t.Errorf("this shouldn't be here: %+v", reading)
		}
	}
}

func TestAStrangeAnswerIsNotASensor(t *testing.T) {
	elsewhere := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere = true }))
	defer other.Close()
	for _, handler := range []http.HandlerFunc{
		func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<html>")) },
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
		func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) },
	} {
		server := httptest.NewServer(handler)
		if got := libre(server.URL); len(got) != 0 {
			t.Error(got)
		}
		server.Close()
	}
	if elsewhere {
		t.Error("a redirect led the question to another address")
	}
}

// hwinfoSample puts together HWiNFO's memory from two devices and three readings.
func hwinfoSample(at time.Time) []byte {
	order := binary.LittleEndian
	const device, reading = 264, 316
	data := make([]byte, hwinfoHeader+2*device+3*reading)
	copy(data, "HWiS")
	order.PutUint64(data[12:], uint64(at.Unix()))
	for i, value := range []uint32{hwinfoHeader, device, 2, hwinfoHeader + 2*device, reading, 3} {
		order.PutUint32(data[20+4*i:], value)
	}
	copy(data[hwinfoHeader+deviceName:], "CPU [#0]: AMD Ryzen 7 5800X: Enhanced")
	copy(data[hwinfoHeader+device+deviceName:], "MSI B550 (Nuvoton NCT6797D)")
	for i, row := range []struct {
		kind, device uint32
		name, unit   string
		value        float64
	}{{1, 0, "CPU (Tctl/Tdie)", "\xb0F", 140}, {2, 1, "+12V", "V", 11.9}, {2, 9, "foreign", "V", 1}} {
		at := data[hwinfoHeader+2*device+i*reading:]
		order.PutUint32(at, row.kind)
		order.PutUint32(at[4:], row.device)
		copy(at[readingName:], row.name)
		copy(at[readingUnit:], row.unit)
		order.PutUint64(at[readingValue:], math.Float64bits(row.value))
	}
	return data
}

func TestHwinfoIsUnderstood(t *testing.T) {
	now := time.Now()
	got := parseHwinfo(hwinfoSample(now), now)
	want := []Reading{{Temperature, CPU, "AMD Ryzen 7 5800X", "CPU (Tctl/Tdie)", 60}, {Voltage, Board, "MSI B550 (Nuvoton NCT6797D)", "+12V", 11.9}}
	if len(got) != 2 || got[1] != want[1] || math.Abs(got[0].Value-60) > 0.01 || got[0].Device != want[0].Device {
		t.Fatalf("%+v", got)
	}
	if old := parseHwinfo(hwinfoSample(now.Add(-time.Hour)), now); old != nil {
		t.Error("old numbers don't describe the present")
	}
}

func TestDamagedHwinfoMemoryIsSafe(t *testing.T) {
	now := time.Now()
	whole := hwinfoSample(now)
	for size := range whole {
		parseHwinfo(whole[:size], now)
	}
	for i := 20; i < hwinfoHeader; i++ {
		damaged := slices.Clone(whole)
		damaged[i] = 0xff
		parseHwinfo(damaged, now)
	}
}

func TestIDSurvivesTheRecording(t *testing.T) {
	reading := Reading{Kind: Voltage, Part: Board, Device: "Nuvoton | NCT6797D", Name: " +12V "}
	got, ok := Parse(reading.ID())
	if !ok || got.Device != "Nuvoton NCT6797D" || got.Name != "+12V" || got.Kind != Voltage || got.Part != Board {
		t.Fatalf("%+v", got)
	}
	if _, ok := Parse("chrome.exe"); ok {
		t.Error("this isn't a sensor")
	}
}

func TestOnlyLongHeatCounts(t *testing.T) {
	var finder HeatFinder
	at := func(second int64, degrees float64) {
		finder.Add(second*1000, []Reading{{Temperature, CPU, "Ryzen", "Tctl", degrees}, {Temperature, GPU, "GeForce", "GPU Hot Spot", 99}})
	}
	at(0, 96) // a single spike
	for second := int64(10); second < 300; second += 10 {
		at(second, 60)
	}
	for second := int64(300); second <= 420; second += 10 {
		at(second, 95+float64(second%20)/10)
	}
	got := finder.Periods()
	if len(got) != 1 || got[0].Part != CPU || got[0].From != 300_000 || got[0].To != 420_000 || got[0].Peak != 96 {
		t.Fatalf("%+v", got)
	}
}

func TestSharedMemoryIsReadOnlyWhenWhole(t *testing.T) {
	now := time.Now()
	memory := make([]byte, SharedSize)
	want := Shared{Readings: []Reading{{Temperature, CPU, "Ryzen", "Tctl/Tdie", 61.5}}, Chip: "ITE IT8688E", Board: "B550"}
	for range 3 { // the change counter grows with every write
		if err := want.Encode(memory, now); err != nil {
			t.Fatal(err)
		}
	}
	got, ok := decodeShared(memory, now)
	if !ok || got.Chip != want.Chip || len(got.Readings) != 1 || got.Readings[0] != want.Readings[0] {
		t.Fatalf("%+v", got)
	}
	if _, ok := decodeShared(memory, now.Add(time.Hour)); ok {
		t.Error("the service stopped, so the numbers are out of date")
	}
	for _, change := range []func([]byte){
		func(m []byte) { m[8]++ }, func(m []byte) { m[4] = 9 }, func(m []byte) { m[0] = 'X' },
		func(m []byte) { m[15] = 0xff }, func(m []byte) { m[sharedHeader] = 'x' },
	} {
		damaged := slices.Clone(memory)
		change(damaged)
		if _, ok := decodeShared(damaged, now); ok {
			t.Error("damaged memory can't pretend to be sensors")
		}
	}
	if err := want.Encode(make([]byte, 40), now); err == nil {
		t.Error("the content has to fit")
	}
}
