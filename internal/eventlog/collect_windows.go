package eventlog

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"

	"blackbox/internal/run"
)

const atMost = 1500 // wpisów z jednego dziennika, od najnowszych

type item struct {
	Provider struct {
		Name string `xml:"Name,attr"`
	} `xml:"System>Provider"`
	ID    int `xml:"System>EventID"`
	Level int `xml:"System>Level"`
	Time  struct {
		Value string `xml:"SystemTime,attr"`
	} `xml:"System>TimeCreated"`
	Log     string   `xml:"System>Channel"`
	Data    []string `xml:"EventData>Data"`
	Message string   `xml:"RenderingInfo>Message"`
}

func collect(from time.Time) ([]Entry, bool, error) {
	var entries []Entry
	var failure error
	cut := false
	for _, log := range []string{"System", "Application"} {
		age := time.Since(from).Milliseconds() + 1000
		filter := fmt.Sprintf("*[System[(Level=1 or Level=2 or Level=3) and TimeCreated[timediff(@SystemTime) <= %d]]]", age)
		output, err := run.Output("wevtutil.exe", "qe", log, "/q:"+filter, "/f:RenderedXml", "/rd:true", fmt.Sprintf("/c:%d", atMost), "/uni:true")
		found := parse(output)
		cut = cut || len(found) >= atMost || err != nil && len(found) > 0
		if err != nil && len(found) == 0 {
			failure = errors.Join(failure, fmt.Errorf("dziennik %s: %w", log, err))
		}
		entries = append(entries, found...)
	}
	if len(entries) > 0 {
		failure = nil
	}
	return entries, cut, failure
}

func parse(output []byte) []Entry {
	var entries []Entry
	decoder := xml.NewDecoder(bytes.NewReader(output)) // wpisy stoją jeden za drugim, bez wspólnego korzenia
	decoder.Strict = false
	for {
		var next item
		if decoder.Decode(&next) != nil {
			return entries
		}
		at, err := time.Parse(time.RFC3339Nano, next.Time.Value)
		if err != nil {
			continue
		}
		message := strings.TrimSpace(next.Message)
		if message == "" { // program nie zostawił opisu, zostają same wartości
			message = strings.TrimSpace(strings.Join(next.Data, ", "))
		}
		entries = append(entries, Entry{Time: at, Level: Level(next.Level), Source: next.Provider.Name, ID: next.ID, Log: next.Log, Message: message})
	}
}
