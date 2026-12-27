package apps

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"blackbox/internal/trash"
)

// Leftover to miejsce, które mogło zostać po programie.
type Leftover struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Kind string `json:"kind"` // "program", "settings" albo "cache"
	Sure bool   `json:"sure"` // program sam podał to miejsce; pozostałe pasują tylko nazwą
}

const (
	shortName  = 3
	sizeLimit  = 4 * time.Second // liczenie rozmiaru nie może trwać dłużej
	mostChecks = 200_000
)

var (
	versions  = regexp.MustCompile(`(?i)\s*(\(.*\)|\bv?\d+(\.\d+)+.*$|\b(x64|x86|64-bit|32-bit)\b)`)
	plainOnly = regexp.MustCompile(`[^\pL\pN]+`)
	// Pod tymi nazwami kryją się rzeczy wspólne dla wielu programów.
	shared = map[string]bool{"microsoft": true, "windows": true, "google": true, "common": true, "commonfiles": true, "programs": true, "packages": true,
		"temp": true, "cache": true, "config": true, "data": true, "local": true, "intel": true, "amd": true, "nvidia": true, "nvidiacorporation": true,
		"java": true, "python": true, "node": true, "steam": false, "fonts": true, "systemd": true, "dconf": true, "autostart": true, "applications": true,
		"driver": true, "drivers": true, "update": true, "updater": true, "launcher": true, "games": true, "game": true, "client": true}
)

// plain sprowadza nazwę do postaci, w której da się ją porównać: bez wersji, spacji i wielkości liter.
func plain(name string) string {
	return plainOnly.ReplaceAllString(strings.ToLower(versions.ReplaceAllString(name, "")), "")
}

// Leftovers szuka miejsc programu, dopóki jest zainstalowany. Folder pasuje tylko wtedy, gdy nazywa się dokładnie tak jak on.
func Leftovers(app App) []Leftover {
	var found []Leftover
	add := func(path, kind string, sure bool) {
		if path == "" || slices.ContainsFunc(found, func(known Leftover) bool { return strings.EqualFold(known.Path, path) }) || !allowed(path) {
			return
		}
		if info, err := os.Lstat(path); err == nil && info.IsDir() {
			found = append(found, Leftover{Path: path, Kind: kind, Sure: sure})
		}
	}
	if app.Location != "" {
		add(filepath.Clean(app.Location), "program", true)
	}
	names := map[string]bool{}
	for _, name := range []string{app.Name, lastPart(app.ID)} {
		if name = plain(name); len(name) >= shortName && !shared[name] {
			names[name] = true
		}
	}
	publisher := plain(app.Publisher)
	for _, place := range homes() {
		for _, entry := range folders(place.path) {
			name := plain(entry)
			full := filepath.Join(place.path, entry)
			if names[name] {
				add(full, place.kind, false)
			}
			if publisher != "" && name == publisher { // np. AppData\Roaming\Producent\Program
				for _, inner := range folders(full) {
					if names[plain(inner)] {
						add(filepath.Join(full, inner), place.kind, false)
					}
				}
			}
		}
	}
	return found
}

func lastPart(id string) string {
	if at := strings.LastIndexByte(id, '.'); at >= 0 {
		return id[at+1:]
	}
	return id
}

func folders(path string) []string {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names
}

// allowed odrzuca katalogi, w których mieszkają inne programy albo sam system.
func allowed(path string) bool {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || filepath.Dir(path) == path {
		return false
	}
	for _, place := range homes() {
		if inside, err := filepath.Rel(place.path, path); err == nil && inside != "." && !strings.HasPrefix(inside, "..") {
			return true
		}
	}
	return false
}

// remaining zostawia z listy to, co przetrwało odinstalowanie, i liczy rozmiary.
func remaining(before []Leftover) []Leftover {
	left := []Leftover{}
	for _, one := range before {
		if info, err := os.Lstat(one.Path); err == nil && info.IsDir() {
			one.Size = weigh(one.Path)
			left = append(left, one)
		}
	}
	return left
}

func weigh(path string) int64 {
	total, count, deadline := int64(0), 0, time.Now().Add(sizeLimit)
	filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if count++; count > mostChecks || time.Now().After(deadline) {
			return filepath.SkipAll
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

type home struct{ path, kind string }

func moveToTrash(path string) error { return trash.Put(path) }
