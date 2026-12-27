package sensors

import (
	"bytes"
	"encoding/binary"
	"math"
	"regexp"
	"strings"
	"time"
)

// HWiNFO's shared memory: a header, a table of devices and a table of readings, all without aligning fields.
const (
	hwinfoHeader  = 44
	hwinfoMost    = 16 << 20
	hwinfoStale   = time.Minute // a closed or paused program leaves old numbers
	deviceName    = 8           // number and instance before the name
	readingName   = 12
	hwinfoText    = 128
	readingUnit   = readingName + 2*hwinfoText
	readingValue  = readingUnit + 16
	leastDevice   = deviceName + hwinfoText
	leastReading  = readingValue + 8
	mostHwinfoRow = 4096
)

var hwinfoKinds = map[uint32]Kind{1: Temperature, 2: Voltage, 3: Fan, 5: Power, 6: Clock}

func parseHwinfo(data []byte, now time.Time) []Reading {
	if len(data) < hwinfoHeader || string(data[:4]) != "HWiS" && string(data[:4]) != "SiWH" {
		return nil
	}
	order := binary.LittleEndian
	field := func(at int) int { return int(order.Uint32(data[at:])) }
	if polled := time.Unix(int64(order.Uint64(data[12:])), 0); now.Sub(polled).Abs() > hwinfoStale {
		return nil
	}
	devices, okDevices := table(data, field(20), field(24), field(28), leastDevice)
	rows, okRows := table(data, field(32), field(36), field(40), leastReading)
	if !okDevices || !okRows {
		return nil
	}
	var result []Reading
	for _, row := range rows {
		kind, known := hwinfoKinds[order.Uint32(row)]
		index := int(order.Uint32(row[4:]))
		if !known || index >= len(devices) {
			continue
		}
		device := latin(devices[index][deviceName : deviceName+hwinfoText])
		value := math.Float64frombits(order.Uint64(row[readingValue:]))
		if kind == Temperature && strings.Contains(latin(row[readingUnit:readingValue]), "F") {
			value = (value - 32) / 1.8
		}
		part := hwinfoPart(device)
		result = append(result, Reading{kind, part, tidy(device), latin(row[readingName : readingName+hwinfoText]), value})
	}
	return result
}

// table cuts the area into rows and makes sure that none goes beyond the data.
func table(data []byte, start, size, count, least int) ([][]byte, bool) {
	if size < least || size > 1<<16 || count < 0 || count > mostHwinfoRow || start < hwinfoHeader || start > len(data) || size*count > len(data)-start {
		return nil, false
	}
	rows := make([][]byte, count)
	for i := range rows {
		rows[i] = data[start+i*size : start+(i+1)*size]
	}
	return rows, true
}

func latin(text []byte) string {
	if end := bytes.IndexByte(text, 0); end >= 0 {
		text = text[:end]
	}
	runes := make([]rune, len(text))
	for i, letter := range text {
		runes[i] = rune(letter)
	}
	return strings.TrimSpace(string(runes))
}

var label = regexp.MustCompile(`^(CPU|GPU|S\.M\.A\.R\.T\.|Drive|Battery|Memory|DIMM|DDR\d)[^:]*:\s*`)

// tidy shortens "CPU [#0]: AMD Ryzen 7 5800X: Enhanced" to the name of the hardware alone.
func tidy(device string) string {
	name, _, _ := strings.Cut(label.ReplaceAllString(device, ""), ": ")
	if name == "" {
		return device
	}
	return name
}

func hwinfoPart(device string) Part {
	for _, known := range []struct {
		prefix string
		part   Part
	}{
		{"CPU", CPU}, {"GPU", GPU}, {"S.M.A.R.T.", Disk}, {"Drive", Disk}, {"DIMM", RAM}, {"DDR", RAM}, {"Memory", RAM}, {"Battery", Battery},
	} {
		if strings.HasPrefix(device, known.prefix) {
			return known.part
		}
	}
	return Board
}
