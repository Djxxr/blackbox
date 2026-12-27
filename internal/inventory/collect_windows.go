package inventory

import (
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"blackbox/internal/run"
	"blackbox/internal/winreg"
)

var collectors = []collector{
	{Programs, programs},
	{Autostart, autostart},
	{Services, func() ([]Item, error) { return services(false) }},
	{Tasks, tasks},
	{Drivers, drivers},
	{System, system},
	{Ports, ports},
	{Settings, settings},
	{Hardware, hardware},
}

const (
	uninstallPath = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`
	runPath       = `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`
	approvedPath  = `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved`
	servicesPath  = `SYSTEM\CurrentControlSet\Services`
	classPath     = `SYSTEM\CurrentControlSet\Control\Class`
	versionPath   = `SOFTWARE\Microsoft\Windows NT\CurrentVersion`
	packagesPath  = `SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\Packages`
	storePath     = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages`
	tcpipPath     = `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces`
	hardwarePath  = `HARDWARE\DESCRIPTION\System`
)

// roots is all the places where Windows keeps the same thing: for the computer and for the user.
var roots = []struct {
	handle syscall.Handle
	view   uint32
	name   string
}{
	{winreg.Machine, winreg.View64, "computer"},
	{winreg.Machine, winreg.View32, "computer, 32-bit"},
	{winreg.User, winreg.View64, "user"},
}

func programs() ([]Item, error) {
	var items []Item
	for _, root := range roots {
		key, err := winreg.Open(root.handle, uninstallPath, root.view)
		if err != nil {
			continue
		}
		key.Each(root.view, func(name string, sub winreg.Key) {
			title := sub.Text("DisplayName")
			hidden, _ := sub.Number("SystemComponent")
			if title == "" || hidden == 1 {
				return
			}
			items = append(items, Item{
				Key: root.name + ":" + name, Name: title, Value: sub.Text("DisplayVersion"), Note: sub.Text("Publisher"),
			})
		})
		key.Close()
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("empty list of programs")
	}
	if store, err := winreg.Open(winreg.User, storePath, winreg.View64); err == nil {
		defer store.Close()
		for _, full := range store.Keys() {
			// Name_Version_Architecture_Resource_Publisher. Only language packs and icons have a resource.
			if parts := strings.Split(full, "_"); len(parts) == 5 && parts[3] == "" {
				items = append(items, Item{
					Key: "store:" + parts[0] + ":" + parts[2], Name: parts[0], Value: parts[1], Note: "Microsoft Store",
				})
			}
		}
	}
	return items, nil
}

func autostart() ([]Item, error) {
	var items []Item
	for _, root := range roots {
		for _, suffix := range []string{"", "Once"} {
			key, err := winreg.Open(root.handle, runPath+suffix, root.view)
			if err != nil {
				continue
			}
			list := "Run"
			if root.view == winreg.View32 {
				list = "Run32"
			}
			for name, command := range key.Values() {
				if suffix == "" && disabled(root.handle, list, name) {
					command = "turned off: " + command
				}
				items = append(items, Item{Key: root.name + suffix + ":" + name, Name: name, Value: command, Note: root.name})
			}
			key.Close()
		}
	}
	for root, base := range map[syscall.Handle]string{winreg.User: os.Getenv("APPDATA"), winreg.Machine: os.Getenv("ProgramData")} {
		directory := filepath.Join(base, `Microsoft\Windows\Start Menu\Programs\Startup`)
		entries, _ := os.ReadDir(directory)
		for _, entry := range entries {
			if entry.Name() == "desktop.ini" {
				continue
			}
			value := "on"
			if disabled(root, "StartupFolder", entry.Name()) {
				value = "off"
			}
			items = append(items, Item{Key: filepath.Join(directory, entry.Name()), Name: entry.Name(), Value: value, Note: "Startup folder"})
		}
	}
	return items, nil
}

// disabled says whether the user turned the entry off in Task Manager. An odd first byte means yes.
func disabled(root syscall.Handle, list, name string) bool {
	key, err := winreg.Open(root, approvedPath+`\`+list, winreg.View64)
	if err != nil {
		return false
	}
	defer key.Close()
	state := key.Bytes(name)
	return len(state) > 0 && state[0]&1 == 1
}

var (
	startNames = map[uint32]string{0: "at system start", 1: "at system start", 2: "automatically", 3: "on demand", 4: "turned off"}
	// Services made separately for each sign-in have a random ending, e.g. CDPUserSvc_4f1a2.
	perSession = regexp.MustCompile(`_[0-9a-f]{4,8}$`)
)

// services returns services or kernel drivers, because Windows keeps them on one list.
func services(kernel bool) ([]Item, error) {
	key, err := winreg.Open(winreg.Machine, servicesPath, winreg.View64)
	if err != nil {
		return nil, err
	}
	defer key.Close()
	var items []Item
	key.Each(winreg.View64, func(name string, sub winreg.Key) {
		kind, known := sub.Number("Type")
		start, _ := sub.Number("Start")
		if !known || (kind&0x3 != 0) != kernel || kind&0x33 == 0 || perSession.MatchString(name) {
			return
		}
		title := sub.Text("DisplayName")
		if title == "" || strings.HasPrefix(title, "@") { // a reference to a translation in a library
			title = name
		}
		path := sub.Text("ImagePath")
		items = append(items, Item{Key: "service:" + name, Name: title, Value: strings.TrimSpace(startNames[start] + ", " + path), Note: name})
	})
	return items, nil
}

func drivers() ([]Item, error) {
	items, err := services(true)
	if err != nil {
		return nil, err
	}
	key, err := winreg.Open(winreg.Machine, classPath, winreg.View64)
	if err != nil {
		return nil, err
	}
	defer key.Close()
	key.Each(winreg.View64, func(class string, devices winreg.Key) {
		devices.Each(winreg.View64, func(index string, device winreg.Key) {
			title, version := device.Text("DriverDesc"), device.Text("DriverVersion")
			if title == "" || version == "" {
				return
			}
			items = append(items, Item{
				Key: "device:" + class + ":" + title, Name: title, Value: version, Note: device.Text("ProviderName"),
			})
		})
	})
	return items, nil
}

// tasks asks the schtasks program, because task files are available only to the administrator.
func tasks() ([]Item, error) {
	output, failure := run.Output("schtasks.exe", "/query", "/xml", "ONE")
	items, err := parseTasks(output)
	if err != nil {
		return nil, errors.Join(err, failure)
	}
	return items, nil
}

var taskPattern = regexp.MustCompile(`(?s)<!-- (\\.*?) -->\s*(<Task .*?</Task>)`)

func parseTasks(output []byte) ([]Item, error) {
	var items []Item
	for _, match := range taskPattern.FindAllSubmatch(output, -1) {
		var task struct {
			Enabled string `xml:"Settings>Enabled"`
			Actions []struct {
				Command   string `xml:"Command"`
				Arguments string `xml:"Arguments"`
			} `xml:"Actions>Exec"`
		}
		if xml.Unmarshal(match[2], &task) != nil {
			continue
		}
		var commands []string
		for _, action := range task.Actions {
			commands = append(commands, strings.TrimSpace(action.Command+" "+action.Arguments))
		}
		value := strings.Join(commands, "; ")
		if value == "" {
			value = "built-in Windows action"
		}
		if task.Enabled == "false" {
			value = "turned off: " + value
		}
		path := perSession.ReplaceAllString(string(match[1]), "")
		items = append(items, Item{Key: path, Name: path[strings.LastIndex(path, `\`)+1:], Value: value, Note: path})
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("empty list of tasks")
	}
	return items, nil
}

var updatePattern = regexp.MustCompile(`KB\d{6,8}`)

func system() ([]Item, error) {
	key, err := winreg.Open(winreg.Machine, versionPath, winreg.View64)
	if err != nil {
		return nil, err
	}
	defer key.Close()
	revision, _ := key.Number("UBR")
	items := []Item{{
		Key: "windows", Name: "Windows",
		Value: fmt.Sprintf("%s, build %s.%d", key.Text("DisplayVersion"), key.Text("CurrentBuild"), revision),
	}}
	if packages, err := winreg.Open(winreg.Machine, packagesPath, winreg.View64); err == nil {
		defer packages.Close()
		for _, name := range packages.Keys() {
			if update := updatePattern.FindString(name); update != "" {
				items = append(items, Item{Key: update, Name: "Update: " + update, Value: "installed"})
			}
		}
	}
	return items, nil
}

var (
	iphlpapi    = syscall.NewLazyDLL("iphlpapi.dll")
	getTCPTable = iphlpapi.NewProc("GetExtendedTcpTable")
	getUDPTable = iphlpapi.NewProc("GetExtendedUdpTable")
)

func ports() ([]Item, error) {
	names := processNames()
	var items []Item
	for _, table := range []struct {
		call         *syscall.LazyProc
		protocol     string
		family, kind uintptr
		row          int // size of a row in bytes
		address      int // where the address begins in a row
		size         int // how many bytes an address has
		port, owner  int
	}{
		{getTCPTable, "TCP", syscall.AF_INET, 3, 24, 4, 4, 8, 20},
		{getTCPTable, "TCP", syscall.AF_INET6, 3, 56, 0, 16, 20, 52},
		{getUDPTable, "UDP", syscall.AF_INET, 1, 12, 0, 4, 4, 8},
		{getUDPTable, "UDP", syscall.AF_INET6, 1, 28, 0, 16, 20, 24},
	} {
		data := wholeTable(table.call, table.family, table.kind)
		if len(data) < 4 {
			continue
		}
		count := int(binary.LittleEndian.Uint32(data))
		for i := range count {
			offset := 4 + i*table.row
			if offset+table.row > len(data) {
				break
			}
			row := data[offset : offset+table.row]
			port := binary.BigEndian.Uint16(row[table.port:])
			pid := binary.LittleEndian.Uint32(row[table.owner:])
			if local := loopback(row[table.address:][:table.size]); worthNoting(table.protocol, port, local) {
				items = append(items, portItem(table.protocol, port, names[pid], local))
			}
		}
	}
	return items, nil
}

func wholeTable(call *syscall.LazyProc, family, kind uintptr) []byte {
	size := uint32(1 << 15)
	for range 5 {
		data := make([]byte, size)
		code, _, _ := call.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)), 0, family, kind, 0)
		if code == 0 {
			return data
		}
		if syscall.Errno(code) != syscall.ERROR_INSUFFICIENT_BUFFER {
			return nil
		}
		size += 1 << 12
	}
	return nil
}

func loopback(address []byte) bool {
	if len(address) == 4 {
		return address[0] == 127
	}
	return address[15] == 1 && !slices.ContainsFunc(address[:15], func(b byte) bool { return b != 0 })
}

func processNames() map[uint32]string {
	names := map[uint32]string{}
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return names
	}
	defer syscall.CloseHandle(snapshot)
	entry := syscall.ProcessEntry32{Size: uint32(unsafe.Sizeof(syscall.ProcessEntry32{}))}
	for err = syscall.Process32First(snapshot, &entry); err == nil; err = syscall.Process32Next(snapshot, &entry) {
		names[entry.ProcessID] = syscall.UTF16ToString(entry.ExeFile[:])
	}
	return names
}

func settings() ([]Item, error) {
	items := hosts(filepath.Join(os.Getenv("SystemRoot"), `System32\drivers\etc\hosts`))
	if key, err := winreg.Open(winreg.Machine, tcpipPath, winreg.View64); err == nil {
		key.Each(winreg.View64, func(_ string, card winreg.Key) {
			servers, source := card.Text("NameServer"), "set manually"
			if servers == "" {
				servers, source = card.Text("DhcpNameServer"), "from the router"
			}
			for _, server := range strings.FieldsFunc(servers, func(r rune) bool { return r == ',' || r == ' ' }) {
				items = append(items, Item{Key: "dns:" + server, Name: "DNS server " + server, Note: source})
			}
		})
		key.Close()
	}
	for _, place := range []struct {
		root       syscall.Handle
		path, name string
	}{
		{winreg.Machine, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, "computer"},
		{winreg.User, `Environment`, "user"},
	} {
		if key, err := winreg.Open(place.root, place.path, winreg.View64); err == nil {
			for _, directory := range strings.Split(key.Text("Path"), ";") {
				if directory != "" {
					items = append(items, Item{Key: "path:" + place.name + ":" + strings.ToLower(directory), Name: directory, Note: "PATH, " + place.name})
				}
			}
			key.Close()
		}
	}
	return items, nil
}

func hardware() ([]Item, error) {
	var items []Item
	if key, err := winreg.Open(winreg.Machine, hardwarePath+`\BIOS`, winreg.View64); err == nil {
		items = append(items,
			Item{Key: "bios", Name: "BIOS", Value: strings.TrimSpace(key.Text("BIOSVersion") + " " + key.Text("BIOSReleaseDate"))},
			Item{Key: "board", Name: "Motherboard", Value: strings.TrimSpace(key.Text("BaseBoardManufacturer") + " " + key.Text("BaseBoardProduct"))})
		key.Close()
	}
	if key, err := winreg.Open(winreg.Machine, hardwarePath+`\CentralProcessor\0`, winreg.View64); err == nil {
		items = append(items, Item{Key: "cpu", Name: "CPU", Value: key.Text("ProcessorNameString")})
		key.Close()
	}
	var kilobytes uint64
	installedMemory := syscall.NewLazyDLL("kernel32.dll").NewProc("GetPhysicallyInstalledSystemMemory")
	if ok, _, _ := installedMemory.Call(uintptr(unsafe.Pointer(&kilobytes))); ok != 0 {
		items = append(items, Item{Key: "ram", Name: "RAM", Value: fmt.Sprintf("%d GB", kilobytes>>20)})
	}
	if key, err := winreg.Open(winreg.Machine, `SYSTEM\CurrentControlSet\Services\disk\Enum`, winreg.View64); err == nil {
		for index, id := range key.Values() {
			if parts := strings.Split(id, `\`); len(parts) > 1 { // SCSI\Disk&Ven_...&Prod_...\numer
				items = append(items, Item{Key: "disk:" + parts[1], Name: "Disk " + index, Value: diskName(parts[1])})
			}
		}
		key.Close()
	}
	return slices.DeleteFunc(items, func(item Item) bool { return item.Value == "" }), nil
}

// diskName zamienia Disk&Ven_Samsung&Prod_SSD_980 na „Samsung SSD 980”.
func diskName(id string) string {
	name := strings.TrimPrefix(id, "Disk")
	for _, prefix := range []string{"&Ven_", "&Prod_", "&Rev_"} {
		name = strings.ReplaceAll(name, prefix, " ")
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(name, "_", " ")), " ")
}
