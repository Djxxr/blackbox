package optimize

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unsafe"
)

const (
	offline = 0x1000   // the file is in the cloud, it isn't on the disk
	recall  = 0x400000 // the same, e.g. OneDrive "online-only"
	reparse = 0x400

	noConfirm = 1 // the Blackbox window already asks for confirmation, together with the size
	noDialog  = 2
	noSound   = 4
)

var (
	shell32    = syscall.NewLazyDLL("shell32.dll")
	queryTrash = shell32.NewProc("SHQueryRecycleBinW")
	emptyTrash = shell32.NewProc("SHEmptyRecycleBinW")
)

func systemRoot() string {
	return filepath.VolumeName(os.Getenv("SystemRoot")) + `\`
}

func attributes(info fs.FileInfo) uint32 {
	if data, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return data.FileAttributes
	}
	return 0
}

func occupied(info fs.FileInfo) int64 {
	if attributes(info)&(offline|recall) != 0 {
		return 0
	}
	return info.Size()
}

func deviceOf(string) uint64 { return 0 }

func elsewhere(info fs.FileInfo, _ uint64) bool {
	return attributes(info)&reparse != 0 && attributes(info)&recall == 0
}

func places() []place {
	local := os.Getenv("LOCALAPPDATA")
	return []place{
		{id: "temp", title: "Temporary files", note: "Left by programs and installers. Only those older than 7 days.", path: os.TempDir(), older: week},
		{id: "dumps", title: "Program crash dumps", note: "Failure records for developers. Keep them if you are reporting a crash to someone.", path: filepath.Join(local, "CrashDumps")},
	}
}

type trashInfo struct {
	size        uint32
	_           uint32
	bytes, many int64
}

func trash() (size, count int64, known bool) {
	info := trashInfo{}
	info.size = uint32(unsafe.Sizeof(info))
	code, _, _ := queryTrash.Call(0, uintptr(unsafe.Pointer(&info)))
	return info.bytes, info.many, code == 0
}

func clearTrash() error {
	if code, _, _ := emptyTrash.Call(0, 0, noConfirm|noDialog|noSound); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

const caseless = true

// Volumes gives the disks that can be scanned. Network drives and discs aren't there.
func Volumes() []string {
	kind := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")
	volumes := []string{systemRoot()}
	for letter := 'A'; letter <= 'Z'; letter++ {
		root := string(letter) + `:\`
		name, _ := syscall.UTF16PtrFromString(root)
		if got, _, _ := kind.Call(uintptr(unsafe.Pointer(name))); got != 3 || strings.EqualFold(root, volumes[0]) {
			continue
		}
		if _, err := os.Stat(root); err == nil {
			volumes = append(volumes, root)
		}
	}
	return volumes
}

func keptPlaces() []string {
	home, _ := os.UserHomeDir()
	root := systemRoot()
	places := []string{
		os.Getenv("SystemRoot") + wholeMark, os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramData"), filepath.Join(os.Getenv("ProgramData"), "Microsoft") + wholeMark,
		filepath.Join(os.Getenv("ProgramFiles"), "WindowsApps") + wholeMark, filepath.Dir(home), home, os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Packages"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft"), filepath.Join(os.Getenv("APPDATA"), "Microsoft"),
		root + "Recovery" + wholeMark, root + "Boot" + wholeMark, root + "EFI" + wholeMark,
	}
	for _, name := range []string{"Documents", "Desktop", "Downloads", "Pictures", "Videos", "Music"} {
		places = append(places, filepath.Join(home, name))
	}
	for _, volume := range Volumes() {
		places = append(places, volume, volume+"System Volume Information"+wholeMark, volume+"$Recycle.Bin"+wholeMark, volume+"pagefile.sys", volume+"hiberfil.sys", volume+"swapfile.sys")
	}
	return slices.DeleteFunc(places, func(place string) bool { return strings.TrimSuffix(place, wholeMark) == "" })
}

func knownPlaces() *labels {
	home, _ := os.UserHomeDir()
	return windowsLabels(windowsLayout{root: systemRoot(), windows: os.Getenv("SystemRoot"), programs: os.Getenv("ProgramFiles"), programs86: os.Getenv("ProgramFiles(x86)"), shared: os.Getenv("ProgramData"),
		home: home, local: os.Getenv("LOCALAPPDATA"), roaming: os.Getenv("APPDATA"), volumes: Volumes()})
}
