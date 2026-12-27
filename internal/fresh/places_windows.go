package fresh

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func Places() []Place {
	user, _ := os.UserHomeDir()
	roaming, local := os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")
	return []Place{ // od najdłuższych, bo AppData leży wewnątrz konta
		{"{LocalLow}", filepath.Join(user, `AppData\LocalLow`)}, {"{Roaming}", roaming}, {"{Local}", local},
		{"{Documents}", filepath.Join(user, "Documents")}, {"{Home}", user},
	}
}

var knownFolders = [][2]string{
	{"{Roaming}", "Code/User"}, {"{Roaming}", "obs-studio/basic"}, {"{Roaming}", "Notepad++"}, {"{Roaming}", ".minecraft/config"},
	{"{Roaming}", ".minecraft/shaderpacks"}, {"{Roaming}", ".minecraft/resourcepacks"}, {"{Roaming}", "PrismLauncher/instances"}, {"{Roaming}", "vlc"},
	{"{Roaming}", "Microsoft/Windows/PowerShell"}, {"{Local}", "Microsoft/PowerToys"}, {"{Local}", "Packages/Microsoft.WindowsTerminal_8wekyb3d8bbwe/LocalState"},
	{"{Documents}", "ShareX"}, {"{Documents}", "Rainmeter"}, {"{Documents}", "My Games"}, {"{Documents}", "Voicemeeter"}, {"{Documents}", "PowerShell"},
	{"{Home}", ".lunarclient/settings"}, {"{Home}", ".config"},
}

func documents() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Documents")
}

var getDriveType = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")

// otherDrives podaje dyski stałe i pendrive'y poza systemowym. Sieciowe pomija, bo potrafią zawiesić odczyt na minutę.
func otherDrives() []string {
	drives := []string{}
	for letter := 'C'; letter <= 'Z'; letter++ {
		root := string(letter) + `:\`
		if strings.EqualFold(root[:2], os.Getenv("SystemDrive")) {
			continue
		}
		name, _ := syscall.UTF16PtrFromString(root)
		const removable, fixed = 2, 3
		if kind, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(name))); kind != removable && kind != fixed {
			continue
		}
		if _, err := os.Stat(root); err == nil {
			drives = append(drives, root)
		}
	}
	return drives
}
