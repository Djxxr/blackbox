package deep

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	mostBoots  = 100
	sameBoot   = 3 * time.Minute // entries about one boot are made together
	bootEvent  = 100
	mostSlow   = 12
	worthNoted = 500 // milliseconds
)

var slowKinds = map[int]string{101: "program", 102: "driver", 103: "service", 109: "device"}

// parseBoots reads the Diagnostics-Performance log.
func parseBoots(output []byte) []BootRun {
	var boots []BootRun
	type part struct {
		at   time.Time
		slow Slow
	}
	var parts []part
	started := map[time.Time]time.Time{} // the entry is written only a few minutes after the start
	decoder := xml.NewDecoder(bytes.NewReader(output))
	decoder.Strict = false
	for {
		var item struct {
			ID   int `xml:"System>EventID"`
			Time struct {
				Value string `xml:"SystemTime,attr"`
			} `xml:"System>TimeCreated"`
			Data []struct {
				Name string `xml:"Name,attr"`
				Text string `xml:",chardata"`
			} `xml:"EventData>Data"`
		}
		if err := decoder.Decode(&item); err != nil {
			if err == io.EOF {
				break
			}
			break // a cut end doesn't invalidate what has already been read
		}
		fields := map[string]string{}
		for _, data := range item.Data {
			fields[data.Name] = strings.TrimSpace(data.Text)
		}
		at, err := time.Parse(time.RFC3339Nano, item.Time.Value)
		if err != nil {
			continue
		}
		if item.ID == bootEvent {
			total, _ := strconv.ParseInt(fields["BootTime"], 10, 64)
			desktop, _ := strconv.ParseInt(fields["MainPathBootTime"], 10, 64)
			if total > 0 {
				boots = append(boots, BootRun{Time: at, Total: total, Desktop: desktop, Update: fields["BootIsRebootAfterInstall"] == "true", Slow: []Slow{}})
				if start, err := time.Parse(time.RFC3339Nano, fields["BootStartTime"]); err == nil {
					started[at] = start
				}
			}
			continue
		}
		kind, known := slowKinds[item.ID]
		took, _ := strconv.ParseInt(fields["TotalTime"], 10, 64)
		name := fields["FriendlyName"]
		if name == "" {
			name = fields["Name"]
		}
		if known && took >= worthNoted && name != "" {
			parts = append(parts, part{at, Slow{kind, name, took}})
		}
	}
	slices.SortFunc(boots, func(a, b BootRun) int { return b.Time.Compare(a.Time) })
	boots = boots[:min(len(boots), mostBoots)]
	for i := range boots {
		for _, part := range parts {
			if part.at.Sub(boots[i].Time).Abs() < sameBoot {
				boots[i].Slow = append(boots[i].Slow, part.slow)
			}
		}
		sortSlow(&boots[i])
		if start, known := started[boots[i].Time]; known {
			boots[i].Time = start
		}
	}
	return boots
}

func sortSlow(boot *BootRun) {
	slices.SortFunc(boot.Slow, func(a, b Slow) int { return int(b.Took - a.Took) })
	boot.Slow = boot.Slow[:min(len(boot.Slow), mostSlow)]
}

var (
	durationPart = regexp.MustCompile(`([\d.]+)(min|ms|s|h)\b`)
	startupTotal = regexp.MustCompile(`= (.+)`)
	beforeSystem = regexp.MustCompile(`((?:[\d.]+(?:min|ms|s|h) ?)+) ?\((?:firmware|loader)\)`)
)

// parseSystemd reads the results of systemd-analyze and systemd-analyze blame.
func parseSystemd(summary, blame string, at time.Time) (BootRun, bool) {
	boot := BootRun{Time: at, Slow: []Slow{}}
	match := startupTotal.FindStringSubmatch(summary)
	if match == nil {
		return boot, false
	}
	boot.Total = milliseconds(match[1])
	for _, part := range beforeSystem.FindAllStringSubmatch(summary, -1) { // the BIOS and the boot menu, where someone may just be choosing
		boot.Total -= milliseconds(part[1])
	}
	for line := range strings.Lines(blame) {
		line = strings.TrimSpace(line)
		cut := strings.LastIndexByte(line, ' ')
		if cut < 0 {
			continue
		}
		if took := milliseconds(line[:cut]); took >= worthNoted {
			boot.Slow = append(boot.Slow, Slow{"service", line[cut+1:], took})
		}
	}
	sortSlow(&boot)
	return boot, boot.Total > 0
}

func milliseconds(text string) int64 {
	units := map[string]float64{"ms": 1, "s": 1000, "min": 60_000, "h": 3_600_000}
	var total float64
	for _, part := range durationPart.FindAllStringSubmatch(text, -1) {
		value, _ := strconv.ParseFloat(part[1], 64)
		total += value * units[part[2]]
	}
	return int64(total)
}
