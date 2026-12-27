package frames

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Supported: on Linux only MangoHud gives frames, so there are logs instead of listening.
const Supported = false

var errLinux = errors.New("on Linux, MangoHud measures FPS and Blackbox reads its logs")

func Run(<-chan struct{}, func(*Session), func() bool) error { return errLinux }
func Denied(error) bool                                      { return false }
func Allow(string, bool) error                               { return errLinux }

var logName = regexp.MustCompile(`^(.+)_\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}\.csv$`)

const mostLogs = 40

var readLogs = struct {
	sync.Mutex
	files map[string]time.Time
}{files: map[string]time.Time{}}

// Logs reads MangoHud logs newer than `since`, from the newest.
func Logs(since time.Time) []*Session {
	readLogs.Lock()
	defer readLogs.Unlock()
	home, _ := os.UserHomeDir()
	folders := []string{home, filepath.Join(home, "mangologs"), filepath.Join(home, "MangoHud")}
	if folder := outputFolder(content(filepath.Join(home, ".config/MangoHud/MangoHud.conf"))); folder != "" {
		folders = append([]string{strings.Replace(folder, "~", home, 1)}, folders...)
	}
	sessions := []*Session{}
	seen := map[string]bool{}
	for _, folder := range folders {
		entries, _ := os.ReadDir(folder)
		for _, entry := range slices.Backward(entries) {
			match := logName.FindStringSubmatch(entry.Name())
			info, err := entry.Info()
			path := filepath.Join(folder, entry.Name())
			if match == nil || err != nil || info.ModTime().Before(since) || seen[path] || len(sessions) >= mostLogs || !info.Mode().IsRegular() {
				continue
			}
			seen[path] = true
			if readLogs.files[path].Equal(info.ModTime()) { // once is enough, because the result is already saved
				continue
			}
			readLogs.files[path] = info.ModTime()
			file, err := os.Open(path)
			if err != nil {
				continue
			}
			if session := parseLog(file, match[1], info.ModTime()); session != nil {
				sessions = append(sessions, session)
			}
			file.Close()
		}
	}
	return sessions
}

func content(path string) string {
	text, _ := os.ReadFile(path)
	return string(text)
}

func outputFolder(config string) string {
	for line := range strings.Lines(config) {
		if name, value, found := strings.Cut(line, "="); found && strings.TrimSpace(name) == "output_folder" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// parseLog reads the frametime column. The end of the file is the end of the game, so the beginning is counted back.
func parseLog(reader io.Reader, game string, ended time.Time) *Session {
	lines := bufio.NewScanner(reader)
	column := -1
	moments := []time.Duration{0}
	for lines.Scan() {
		cells := strings.Split(lines.Text(), ",")
		if column < 0 {
			column = slices.Index(cells, "frametime")
			continue
		}
		if column >= len(cells) {
			continue
		}
		value, err := strconv.ParseFloat(cells[column], 64)
		if err != nil || value <= 0 {
			continue
		}
		if value > 1000 { // older versions give microseconds
			value /= 1000
		}
		moments = append(moments, moments[len(moments)-1]+time.Duration(value*float64(time.Millisecond)))
	}
	session := Analyze(game, ended.Add(-moments[len(moments)-1]), moments)
	if session != nil {
		session.Source = "MangoHud"
	}
	return session
}
