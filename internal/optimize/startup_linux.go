package optimize

import (
	"os"
	"path/filepath"
	"strings"
)

const systemAutostart = "/etc/xdg/autostart"

func userAutostart() string {
	base, _ := os.UserConfigDir()
	return filepath.Join(base, "autostart")
}

// startup joins the entries of the system and of the user. A user's file of the same name replaces the system one.
func startup() []StartupItem {
	found := map[string]StartupItem{}
	for _, directory := range []string{systemAutostart, userAutostart()} {
		paths, _ := filepath.Glob(filepath.Join(directory, "*.desktop"))
		for _, path := range paths {
			content, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			field := func(name string) string { return desktopField(string(content), name) }
			found[filepath.Base(path)] = StartupItem{
				ID: filepath.Base(path), Name: field("Name"), Command: field("Exec"), Program: programOf(field("Exec")),
				Enabled: field("Hidden") != "true" && field("X-GNOME-Autostart-enabled") != "false",
			}
		}
	}
	var items []StartupItem
	for _, item := range found {
		items = append(items, item)
	}
	return items
}

func desktopField(content, name string) string {
	for line := range strings.Lines(content) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), name+"="); ok {
			return value
		}
	}
	return ""
}

// setStartup saves a copy of the entry in the user's folder. It doesn't touch system files.
func setStartup(item StartupItem, on bool) error {
	own := filepath.Join(userAutostart(), item.ID)
	content, err := os.ReadFile(own)
	if os.IsNotExist(err) {
		content, err = os.ReadFile(filepath.Join(systemAutostart, item.ID))
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(userAutostart(), 0o755); err != nil {
		return err
	}
	return os.WriteFile(own, []byte(withHidden(string(content), !on)), 0o644)
}

func withHidden(content string, hidden bool) string {
	var lines []string
	for line := range strings.Lines(content) {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "Hidden=") || strings.HasPrefix(line, "X-GNOME-Autostart-enabled=") {
			continue
		}
		lines = append(lines, line)
		if line == "[Desktop Entry]" && hidden {
			lines = append(lines, "Hidden=true")
		}
	}
	return strings.Join(lines, "\n") + "\n"
}
