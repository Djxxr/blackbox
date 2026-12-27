package fresh

import (
	"os"
	"path/filepath"
)

func Places() []Place {
	user, _ := os.UserHomeDir()
	return []Place{{"{Config}", filepath.Join(user, ".config")}, {"{Share}", filepath.Join(user, ".local/share")}, {"{Home}", user}}
}

var knownFolders = [][2]string{
	{"{Config}", "Code/User"}, {"{Config}", "obs-studio/basic"}, {"{Config}", "fish"}, {"{Config}", "kitty"}, {"{Config}", "alacritty"}, {"{Config}", "nvim"},
	{"{Config}", "hypr"}, {"{Config}", "MangoHud"}, {"{Config}", "mpv"}, {"{Config}", "vlc"}, {"{Config}", "gtk-3.0"}, {"{Config}", "gtk-4.0"},
	{"{Share}", "PrismLauncher/instances"}, {"{Share}", "konsole"}, {"{Share}", "fonts"}, {"{Home}", ".minecraft/config"}, {"{Home}", ".minecraft/shaderpacks"},
}

func documents() string {
	home, _ := os.UserHomeDir()
	if info, err := os.Stat(filepath.Join(home, "Documents")); err == nil && info.IsDir() {
		return filepath.Join(home, "Documents")
	}
	return home
}

// otherDrives gives what the desktop mounted for this account.
func otherDrives() []string {
	drives := []string{}
	name := filepath.Base(os.Getenv("HOME"))
	for _, place := range []string{"/run/media/" + name, "/media/" + name} {
		entries, _ := os.ReadDir(place)
		for _, entry := range entries {
			if entry.IsDir() {
				drives = append(drives, filepath.Join(place, entry.Name()))
			}
		}
	}
	return drives
}
