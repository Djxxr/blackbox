package box

import (
	"encoding/json"
	"os"
	"path/filepath"

	"blackbox/internal/trace"
)

const traceFile = "freeze.json"

// Trace zwraca ostatnie nagranie freeze'a albo nil.
func (b *Box) Trace() *trace.Report {
	content, err := os.ReadFile(filepath.Join(b.directory, traceFile))
	if err != nil {
		return nil
	}
	var report trace.Report
	if json.Unmarshal(content, &report) != nil {
		return nil
	}
	return &report
}

func (b *Box) KeepTrace(report trace.Report) error {
	content, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return replace(filepath.Join(b.directory, traceFile), content)
}
