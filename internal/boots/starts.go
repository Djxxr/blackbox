package boots

import (
	"bytes"
	"cmp"
	"encoding/xml"
	"slices"
	"strconv"
	"strings"
	"time"
)

const signsIn = 20 * time.Minute // someone may turn the computer on and go for a coffee

// parseStarts reads entries of the System log. Some versions of Windows 11 don't write the type of a boot after Fast Startup,
// so a sign-in with nothing before it stays, only without a known kind.
func parseStarts(output []byte) []Start {
	type mark struct {
		at     int64
		kind   Kind
		signIn bool
	}
	var marks []mark
	decoder := xml.NewDecoder(bytes.NewReader(output))
	decoder.Strict = false
	for {
		var item struct {
			Provider struct {
				Name string `xml:"Name,attr"`
			} `xml:"System>Provider"`
			Time struct {
				Value string `xml:"SystemTime,attr"`
			} `xml:"System>TimeCreated"`
			Data []struct {
				Name string `xml:"Name,attr"`
				Text string `xml:",chardata"`
			} `xml:"EventData>Data"`
		}
		if decoder.Decode(&item) != nil {
			break
		}
		at, err := time.Parse(time.RFC3339Nano, item.Time.Value)
		if err != nil {
			continue
		}
		one := mark{at: at.UnixMilli()}
		switch item.Provider.Name {
		case "Microsoft-Windows-Kernel-General":
			one.kind = Full
		case "Microsoft-Windows-Kernel-Boot":
			one.kind = Full
			for _, data := range item.Data {
				if data.Name == "BootType" {
					kind, _ := strconv.ParseUint(strings.TrimSpace(data.Text), 0, 32)
					one.kind = map[uint64]Kind{0: Full, 1: Fast}[kind]
				}
			}
			if one.kind == "" {
				continue // waking from hibernation isn't a start
			}
		case "Microsoft-Windows-Winlogon":
			one.signIn = true
		default:
			continue
		}
		marks = append(marks, one)
	}
	slices.SortStableFunc(marks, func(a, b mark) int { return cmp.Compare(a.at, b.at) })
	var starts []Start
	for _, one := range marks {
		var last *Start
		if len(starts) > 0 {
			last = &starts[len(starts)-1]
		}
		switch near := last != nil && one.at-last.At < signsIn.Milliseconds(); {
		case one.signIn && near && last.SignIn == 0:
			last.SignIn = one.at
		case one.signIn:
			starts = append(starts, Start{At: one.at, Kind: Other, SignIn: one.at})
		case near && last.SignIn == 0 && one.at-last.At < time.Minute.Milliseconds(): // two entries about the same boot
			if one.kind == Fast {
				last.Kind = Fast
			}
		default:
			starts = append(starts, Start{At: one.at, Kind: one.kind})
		}
	}
	return starts
}
