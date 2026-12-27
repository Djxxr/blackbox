package optimize

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStartupCanBeSwitchedOffAndBack(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(config, "autostart", "discord.desktop")
	original := "[Desktop Entry]\nType=Application\nName=Discord\nExec=/usr/bin/discord --start-minimized\n"
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(original), 0o644)
	enabled := func() bool {
		for _, item := range Startup() {
			if item.ID == "discord.desktop" {
				return item.Enabled && item.Program == "discord"
			}
		}
		t.Fatal("wpis zniknął")
		return false
	}
	if !enabled() || SetStartup("discord.desktop", false) != nil || enabled() || SetStartup("discord.desktop", true) != nil || !enabled() {
		t.Fatal("przełącznik nie is running")
	}
	if content, _ := os.ReadFile(path); string(content) != original {
		t.Fatalf("po powrocie plik ma być taki jak na początku:\n%s", content)
	}
	if SetStartup("nie-ma.desktop", false) != ErrUnknown {
		t.Fatal("przyjęto nieznany wpis")
	}
}
