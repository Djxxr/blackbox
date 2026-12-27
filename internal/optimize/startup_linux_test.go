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
		t.Fatal("the entry disappeared")
		return false
	}
	if !enabled() || SetStartup("discord.desktop", false) != nil || enabled() || SetStartup("discord.desktop", true) != nil || !enabled() {
		t.Fatal("the switch doesn't work")
	}
	if content, _ := os.ReadFile(path); string(content) != original {
		t.Fatalf("after going back the file should be the same as at the beginning:\n%s", content)
	}
	if SetStartup("missing.desktop", false) != ErrUnknown {
		t.Fatal("an unknown entry was accepted")
	}
}
