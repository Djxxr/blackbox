package optimize

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"blackbox/internal/winreg"
)

const (
	runPath      = `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`
	approvedPath = `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\`
	userRun      = "user:"
	userFolder   = "folder:"
)

func startup() []StartupItem {
	var items []StartupItem
	for _, root := range []struct {
		handle syscall.Handle
		view   uint32
		list   string
		prefix string
	}{
		{winreg.User, winreg.View64, "Run", userRun},
		{winreg.Machine, winreg.View64, "Run", "machine:"},
		{winreg.Machine, winreg.View32, "Run32", "machine32:"},
	} {
		key, err := winreg.Open(root.handle, runPath, root.view)
		if err != nil {
			continue
		}
		for name, command := range key.Values() {
			items = append(items, StartupItem{
				ID: root.prefix + name, Name: name, Command: command, Program: programOf(command),
				Enabled: approved(root.handle, root.list, name), Locked: root.handle == winreg.Machine,
			})
		}
		key.Close()
	}
	for _, folder := range []struct {
		handle syscall.Handle
		base   string
		prefix string
	}{{winreg.User, os.Getenv("APPDATA"), userFolder}, {winreg.Machine, os.Getenv("ProgramData"), "common:"}} {
		directory := filepath.Join(folder.base, `Microsoft\Windows\Start Menu\Programs\Startup`)
		entries, _ := os.ReadDir(directory)
		for _, entry := range entries {
			if name := entry.Name(); name != "desktop.ini" {
				items = append(items, StartupItem{
					ID: folder.prefix + name, Name: name[:len(name)-len(filepath.Ext(name))], Command: filepath.Join(directory, name),
					Enabled: approved(folder.handle, "StartupFolder", name), Locked: folder.handle == winreg.Machine,
				})
			}
		}
	}
	return items
}

// approved czyta ten sam znacznik, którego używa Menedżer zadań. Nieparzysty pierwszy bajt znaczy „wyłączony”.
func approved(root syscall.Handle, list, name string) bool {
	key, err := winreg.Open(root, approvedPath+list, winreg.View64)
	if err != nil {
		return true
	}
	defer key.Close()
	state := key.Bytes(name)
	return len(state) == 0 || state[0]&1 == 0
}

func setStartup(item StartupItem, on bool) error {
	list, name := "Run", item.ID[len(userRun):]
	if item.ID[:len(userRun)] != userRun {
		list, name = "StartupFolder", item.ID[len(userFolder):]
	}
	return winreg.SetUserBytes(approvedPath+list, name, approvedState(on, time.Now()))
}

// approvedState: 2 to włączony, 3 to wyłączony razem z chwilą wyłączenia. Tak zapisuje to Menedżer zadań.
func approvedState(on bool, now time.Time) []byte {
	state := make([]byte, 12)
	state[0] = 2
	if !on {
		state[0] = 3
		stamp := syscall.NsecToFiletime(now.UnixNano())
		binary.LittleEndian.PutUint32(state[4:], stamp.LowDateTime)
		binary.LittleEndian.PutUint32(state[8:], stamp.HighDateTime)
	}
	return state
}
