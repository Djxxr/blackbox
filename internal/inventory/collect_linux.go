package inventory

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"blackbox/internal/run"
)

var collectors = []collector{
	{Programs, programs},
	{Autostart, autostart},
	{Services, func() ([]Item, error) { return units(".service", ".socket") }},
	{Tasks, tasks},
	{Drivers, drivers},
	{System, system},
	{Ports, ports},
	{Settings, settings},
	{Hardware, hardware},
}

func programs() ([]Item, error) {
	var items []Item
	add := func(source, name, version, note string) {
		items = append(items, Item{Key: source + ":" + name, Name: name, Value: version, Note: note})
	}
	descriptions, _ := filepath.Glob("/var/lib/pacman/local/*/desc")
	for _, path := range descriptions {
		fields := sections(read(path))
		add("pacman", fields["NAME"], fields["VERSION"], fields["DESC"])
	}
	for _, block := range strings.Split(read("/var/lib/dpkg/status"), "\n\n") {
		fields := pairs(block, ": ")
		if strings.HasSuffix(fields["Status"], " installed") {
			name := fields["Package"]
			if architecture := fields["Architecture"]; architecture == "i386" {
				name += ":i386"
			}
			add("dpkg", name, fields["Version"], fields["Description"])
		}
	}
	if exists("/var/lib/rpm") || exists("/usr/lib/sysimage/rpm") {
		output, err := run.Output("rpm", "-qa", "--qf", `%{NAME}\t%{VERSION}-%{RELEASE}\t%{SUMMARY}\n`)
		if err == nil {
			for line := range strings.Lines(string(output)) {
				if parts := strings.SplitN(strings.TrimSpace(line), "\t", 3); len(parts) == 3 {
					add("rpm", parts[0], parts[1], parts[2])
				}
			}
		}
	}
	home, _ := os.UserHomeDir()
	for _, root := range []string{"/var/lib/flatpak/app", filepath.Join(home, ".local/share/flatpak/app")} {
		apps, _ := os.ReadDir(root)
		for _, app := range apps {
			version, _ := os.Readlink(filepath.Join(root, app.Name(), "current/active"))
			add("flatpak", app.Name(), shorten(filepath.Base(version)), "Flatpak")
		}
	}
	links, _ := filepath.Glob("/snap/*/current")
	for _, link := range links {
		revision, _ := os.Readlink(link)
		add("snap", filepath.Base(filepath.Dir(link)), "wydanie "+revision, "Snap")
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("nieznany menedżer pakietów")
	}
	return items, nil
}

func autostart() ([]Item, error) {
	home, _ := os.UserHomeDir()
	var items []Item
	for _, directory := range []string{"/etc/xdg/autostart", filepath.Join(home, ".config/autostart")} {
		paths, _ := filepath.Glob(filepath.Join(directory, "*.desktop"))
		for _, path := range paths {
			fields := pairs(read(path), "=")
			value := fields["Exec"]
			if fields["Hidden"] == "true" || fields["X-GNOME-Autostart-enabled"] == "false" {
				value = "wyłączony: " + value
			}
			items = append(items, Item{Key: path, Name: fields["Name"], Value: value, Note: directory})
		}
	}
	return items, nil
}

// units zwraca jednostki systemd, które startują same, czyli te z dowiązaniem w katalogu *.wants.
func units(extensions ...string) ([]Item, error) {
	home, _ := os.UserHomeDir()
	var items []Item
	for scope, root := range map[string]string{
		"systemowa":   "/etc/systemd/system",
		"użytkownika": filepath.Join(home, ".config/systemd/user"),
	} {
		links, _ := filepath.Glob(filepath.Join(root, "*.wants/*"))
		for _, link := range links {
			name := filepath.Base(link)
			if slices.Contains(extensions, filepath.Ext(name)) {
				target, _ := os.Readlink(link)
				items = append(items, Item{Key: scope + ":" + name, Name: name, Value: target, Note: "usługa " + scope})
			}
		}
	}
	return items, nil
}

func tasks() ([]Item, error) {
	items, err := units(".timer")
	files, _ := filepath.Glob("/etc/cron.*/*")
	for _, path := range append(files, "/etc/crontab") {
		if content, err := os.ReadFile(path); err == nil && !strings.HasPrefix(filepath.Base(path), ".") {
			items = append(items, Item{Key: path, Value: fingerprint(content), Note: "cron"})
		}
	}
	if output, err := run.Output("crontab", "-l"); err == nil {
		for line := range strings.Lines(string(output)) {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				items = append(items, Item{Key: "crontab:" + line, Name: line, Note: "cron użytkownika"})
			}
		}
	}
	return items, err
}

func drivers() ([]Item, error) {
	items := []Item{{Key: "kernel", Name: "Jądro systemu", Value: read("/proc/sys/kernel/osrelease")}}
	if version := read("/sys/module/nvidia/version"); version != "" {
		items = append(items, Item{Key: "nvidia", Name: "Sterownik NVIDIA", Value: version})
	}
	return items, nil
}

func system() ([]Item, error) {
	release := pairs(read("/etc/os-release"), "=")
	version := strings.Trim(release["VERSION"], `"`)
	if version == "" {
		version = strings.Trim(release["BUILD_ID"], `"`)
	}
	return []Item{
		{Key: "release", Name: strings.Trim(release["PRETTY_NAME"], `"`), Value: version},
		{Key: "cmdline", Name: "Parametry startu jądra", Value: read("/proc/cmdline")},
	}, nil
}

func ports() ([]Item, error) {
	owners := socketOwners()
	var items []Item
	for file, protocol := range map[string]string{"tcp": "TCP", "tcp6": "TCP", "udp": "UDP", "udp6": "UDP"} {
		content := read("/proc/net/" + file)
		for line := range strings.Lines(content) {
			fields := strings.Fields(line)
			if len(fields) < 10 || protocol == "TCP" && fields[3] != "0A" || protocol == "UDP" && fields[3] != "07" {
				continue
			}
			address, hexadecimal, _ := strings.Cut(fields[1], ":")
			port, err := strconv.ParseUint(hexadecimal, 16, 16)
			if err != nil {
				continue
			}
			local := address == "0100007F" || address == "00000000000000000000000001000000"
			if worthNoting(protocol, uint16(port), local) {
				items = append(items, portItem(protocol, uint16(port), owners[fields[9]], local))
			}
		}
	}
	return items, nil
}

// socketOwners wie tylko o procesach zalogowanego użytkownika. Reszta wymaga uprawnień administratora.
func socketOwners() map[string]string {
	owners := map[string]string{}
	links, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	for _, link := range links {
		target, err := os.Readlink(link)
		if inode, found := strings.CutPrefix(target, "socket:["); err == nil && found {
			owners[strings.TrimSuffix(inode, "]")] = read(filepath.Join(filepath.Dir(filepath.Dir(link)), "comm"))
		}
	}
	return owners
}

func settings() ([]Item, error) {
	items := hosts("/etc/hosts")
	for line := range strings.Lines(read("/etc/resolv.conf")) {
		if server, found := strings.CutPrefix(strings.TrimSpace(line), "nameserver "); found {
			items = append(items, Item{Key: "dns:" + server, Name: "Serwer DNS " + server})
		}
	}
	for _, path := range []string{"/etc/fstab", "/etc/environment", "/etc/default/grub", "/etc/pacman.conf", "/etc/ssh/sshd_config"} {
		if content, err := os.ReadFile(path); err == nil {
			items = append(items, Item{Key: path, Value: fingerprint(content), Note: "treść pliku"})
		}
	}
	return items, nil
}

func hardware() ([]Item, error) {
	items := []Item{
		{Key: "bios", Name: "BIOS", Value: read("/sys/class/dmi/id/bios_version")},
		{Key: "board", Name: "Płyta główna", Value: read("/sys/class/dmi/id/board_name")},
	}
	for line := range strings.Lines(read("/proc/cpuinfo")) {
		if key, value, found := strings.Cut(line, ":"); found && strings.TrimSpace(key) == "model name" {
			items = append(items, Item{Key: "cpu", Name: "CPU", Value: strings.TrimSpace(value)})
			break
		}
	}
	memory := strings.Fields(pairs(read("/proc/meminfo"), ":")["MemTotal"])
	if len(memory) > 0 {
		kilobytes, _ := strconv.ParseFloat(memory[0], 64)
		items = append(items, Item{Key: "ram", Name: "RAM", Value: fmt.Sprintf("%.0f GB", kilobytes/1024/1024)})
	}
	models, _ := filepath.Glob("/sys/block/*/device/model")
	for _, path := range models {
		disk := strings.Split(path, "/")[3]
		items = append(items, Item{Key: "disk:" + disk, Name: "Dysk " + disk, Value: read(path)})
	}
	return slices.DeleteFunc(items, func(item Item) bool { return item.Value == "" }), nil
}

func read(path string) string {
	content, _ := os.ReadFile(path)
	return strings.TrimSpace(string(content))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// pairs czyta proste pliki „klucz, separator, wartość”. Liczy się pierwsze wystąpienie klucza.
func pairs(content, separator string) map[string]string {
	fields := map[string]string{}
	for line := range strings.Lines(content) {
		if key, value, found := strings.Cut(strings.TrimRight(line, "\n"), separator); found {
			if _, seen := fields[key]; !seen {
				fields[key] = strings.TrimSpace(value)
			}
		}
	}
	return fields
}

// sections czyta opisy pacmana: nagłówek %NAZWA%, a pod nim wartość.
func sections(content string) map[string]string {
	fields := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewBufferString(content))
	for scanner.Scan() {
		if key := scanner.Text(); strings.HasPrefix(key, "%") && scanner.Scan() {
			fields[strings.Trim(key, "%")] = scanner.Text()
		}
	}
	return fields
}

func shorten(hash string) string { return hash[:min(len(hash), 12)] }
