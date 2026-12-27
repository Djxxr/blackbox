package eventlog

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"strconv"
	"time"

	"blackbox/internal/run"
)

const atMost = 4000

func collect(from time.Time) ([]Entry, bool, error) {
	output, err := run.Output("journalctl", "-o", "json", "--no-pager", "-r", "-n", strconv.Itoa(atMost), "-p", "warning",
		"--since=@"+strconv.FormatInt(from.Unix(), 10), "--output-fields=MESSAGE,PRIORITY,SYSLOG_IDENTIFIER,_COMM,_TRANSPORT")
	entries := parse(output)
	if len(entries) > 0 {
		return entries, len(entries) >= atMost || err != nil, nil
	}
	return nil, false, err
}

func parse(output []byte) []Entry {
	var entries []Entry
	scanner := bufio.NewScanner(bytes.NewReader(output))
	scanner.Buffer(nil, 1<<22)
	for scanner.Scan() {
		var line map[string]any
		if json.Unmarshal(scanner.Bytes(), &line) != nil {
			continue
		}
		text := func(name string) string { value, _ := line[name].(string); return value }
		microseconds, err := strconv.ParseInt(text("__REALTIME_TIMESTAMP"), 10, 64)
		if err != nil || text("MESSAGE") == "" { // binary content comes as a list of numbers
			continue
		}
		level := Warning
		switch text("PRIORITY") {
		case "0", "1", "2":
			level = Critical
		case "3":
			level = Error
		}
		entries = append(entries, Entry{
			Time: time.UnixMicro(microseconds), Level: level, Log: cmp.Or(text("_TRANSPORT"), "journal"),
			Source: cmp.Or(text("SYSLOG_IDENTIFIER"), text("_COMM"), "journal"), Message: text("MESSAGE"),
		})
	}
	return entries
}
