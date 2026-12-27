package box

import (
	"encoding/json"
	"os"
	"path/filepath"

	"blackbox/internal/maintain"
)

const maintenanceFile = "maintenance.json"

// Maintenance returns the last result of each task.
func (b *Box) Maintenance() map[string]maintain.Result {
	b.careMutex.Lock()
	defer b.careMutex.Unlock()
	return b.readMaintenance()
}

func (b *Box) readMaintenance() map[string]maintain.Result {
	results := map[string]maintain.Result{}
	if content, err := os.ReadFile(filepath.Join(b.directory, maintenanceFile)); err == nil {
		json.Unmarshal(content, &results)
	}
	return results
}

func (b *Box) KeepMaintenance(result maintain.Result) error {
	b.careMutex.Lock()
	defer b.careMutex.Unlock()
	results := b.readMaintenance()
	results[result.ID] = result
	content, err := json.Marshal(results)
	if err != nil {
		return err
	}
	return replace(filepath.Join(b.directory, maintenanceFile), content)
}
