package apps

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"blackbox/internal/run"
)

func removable(string) bool { return false }

var trusted bool

var errElevate = errors.New("this package has to be installed on a standard account")

// managers chooses the distribution's manager, and Flatpak if it is here too.
func managers() []manager {
	var found []manager
	has := func(program string) bool { _, err := exec.LookPath(program); return err == nil }
	switch {
	case has("pacman"):
		found = append(found, pacman{})
	case has("apt-get") && has("dpkg-query"):
		found = append(found, apt{})
	case has("dnf"):
		found = append(found, dnf{})
	}
	if has("flatpak") {
		found = append(found, flatpak{})
	}
	return found
}

func text(ctx context.Context, name string, arguments ...string) (string, error) {
	command := run.Hidden(ctx, name, arguments...)
	command.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "DEBIAN_FRONTEND=noninteractive")
	var complaints strings.Builder
	command.Stderr = &complaints
	output, err := command.Output()
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		lines := strings.Split(strings.TrimSpace(complaints.String()), "\n")
		if last := lines[len(lines)-1]; last != "" {
			err = errors.New(last)
		}
	}
	return string(output), err
}

func only(_ string, err error) error { return err }

func each(output string, visit func(line string)) {
	lines := bufio.NewScanner(strings.NewReader(output))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		visit(lines.Text())
	}
}

type pacman struct{}

func (pacman) name() string { return "pacman" }

// whole: Arch doesn't support updating single packages, because it breaks dependencies.
func (pacman) whole() bool { return true }

func (pacman) installed(ctx context.Context) ([]App, error) {
	output, err := text(ctx, "pacman", "-Qei") // only those installed on purpose, no dependencies
	apps := parsePacman(output)
	newer, _ := text(ctx, "pacman", "-Qu") // by the last downloaded package list
	updates := map[string]string{}
	each(newer, func(line string) {
		if fields := strings.Fields(line); len(fields) >= 4 && fields[2] == "->" {
			updates[fields[0]] = fields[3]
		}
	})
	for i := range apps {
		apps[i].Available = updates[apps[i].ID]
	}
	return apps, err
}

func parsePacman(output string) []App {
	var apps []App
	var app App
	each(output+"\n", func(line string) {
		name, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(name) {
		case "":
			if app.ID != "" {
				apps = append(apps, app)
			}
			app = App{}
		case "Name":
			app.ID, app.Name, app.Source = value, value, "pacman"
		case "Version":
			app.Version = value
		case "Installed Size":
			app.Size = parseSize(value)
		case "Groups":
			app.System = strings.Contains(value, "base")
		}
	})
	return apps
}

func parseSize(value string) int64 {
	number, unit, _ := strings.Cut(value, " ")
	amount, _ := strconv.ParseFloat(strings.ReplaceAll(number, ",", "."), 64)
	return int64(amount * map[string]float64{"B": 1, "KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "kB": 1e3, "MB": 1e6, "GB": 1e9}[unit])
}

func (pacman) search(ctx context.Context, query string) ([]App, error) {
	output, err := text(ctx, "pacman", "-Ss", query)
	var apps []App
	each(output, func(line string) {
		if strings.HasPrefix(line, " ") {
			if len(apps) > 0 {
				apps[len(apps)-1].Publisher = strings.TrimSpace(line) // the description helps to choose the right package
			}
			return
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return
		}
		if _, name, found := strings.Cut(fields[0], "/"); found {
			apps = append(apps, App{ID: name, Name: name, Version: fields[1], Source: "pacman"})
		}
	})
	if len(apps) == 0 {
		err = nil // pacman ends with an error when it finds nothing
	}
	return apps, err
}

func (pacman) run(ctx context.Context, operation Operation, app App) error {
	switch operation {
	case Install:
		return only(text(ctx, "pacman", "-S", "--needed", "--noconfirm", "--", app.ID))
	case Update:
		return only(text(ctx, "pacman", "-Syu", "--noconfirm"))
	}
	return only(text(ctx, "pacman", "-Rs", "--noconfirm", "--", app.ID))
}

type apt struct{}

func (apt) name() string { return "apt" }
func (apt) whole() bool  { return false }

func (apt) installed(ctx context.Context) ([]App, error) {
	manual := map[string]bool{}
	output, _ := text(ctx, "apt-mark", "showmanual")
	each(output, func(line string) { manual[strings.TrimSpace(line)] = true })
	output, err := text(ctx, "dpkg-query", "-W", `-f=${Package}\t${Version}\t${Installed-Size}\t${Priority}\t${db:Status-Status}\n`)
	var apps []App
	each(output, func(line string) {
		fields := strings.Split(line, "\t")
		if len(fields) < 5 || fields[4] != "installed" || !manual[fields[0]] {
			return
		}
		size, _ := strconv.ParseInt(fields[2], 10, 64)
		apps = append(apps, App{ID: fields[0], Name: fields[0], Version: fields[1], Size: size << 10, Source: "apt",
			System: fields[3] == "required" || fields[3] == "important"})
	})
	newer, _ := text(ctx, "apt-get", "--just-print", "upgrade") // installs nothing, only says what it would do
	updates := parseApt(newer)
	for i := range apps {
		apps[i].Available = updates[apps[i].ID]
	}
	return apps, err
}

// parseApt reads lines like: Inst curl [7.88.1-10] (7.88.1-11 Debian:12 [amd64])
func parseApt(output string) map[string]string {
	updates := map[string]string{}
	each(output, func(line string) {
		if rest, found := strings.CutPrefix(line, "Inst "); found {
			name, _, _ := strings.Cut(rest, " ")
			if _, after, found := strings.Cut(rest, "("); found && strings.Contains(rest, "[") {
				updates[name], _, _ = strings.Cut(after, " ")
			}
		}
	})
	return updates
}

func (apt) search(ctx context.Context, query string) ([]App, error) {
	output, err := text(ctx, "apt-cache", "search", "--", query)
	var apps []App
	each(output, func(line string) {
		if name, about, found := strings.Cut(line, " - "); found && len(apps) < 400 {
			apps = append(apps, App{ID: name, Name: name, Publisher: about, Source: "apt"})
		}
	})
	return apps, err
}

func (apt) run(ctx context.Context, operation Operation, app App) error {
	switch {
	case operation == Install:
		return only(text(ctx, "apt-get", "-y", "install", "--", app.ID))
	case operation == Update && app.ID == "":
		if _, err := text(ctx, "apt-get", "update"); err != nil {
			return err
		}
		return only(text(ctx, "apt-get", "-y", "upgrade"))
	case operation == Update:
		return only(text(ctx, "apt-get", "-y", "install", "--only-upgrade", "--", app.ID))
	}
	return only(text(ctx, "apt-get", "-y", "remove", "--", app.ID))
}

type dnf struct{}

func (dnf) name() string { return "dnf" }
func (dnf) whole() bool  { return false }

func (dnf) installed(ctx context.Context) ([]App, error) {
	output, err := text(ctx, "dnf", "repoquery", "--userinstalled", "--queryformat", "%{name}\t%{version}-%{release}\t%{installsize}\n")
	var apps []App
	seen := map[string]bool{}
	each(output, func(line string) {
		fields := strings.Split(line, "\t")
		if len(fields) < 3 || seen[fields[0]] {
			return
		}
		seen[fields[0]] = true
		size, _ := strconv.ParseInt(fields[2], 10, 64)
		apps = append(apps, App{ID: fields[0], Name: fields[0], Version: fields[1], Size: size, Source: "dnf"})
	})
	newer, _ := text(ctx, "dnf", "-q", "check-update") // ends with code 100 when there is something
	updates := map[string]string{}
	each(newer, func(line string) {
		if fields := strings.Fields(line); len(fields) == 3 {
			if at := strings.LastIndexByte(fields[0], '.'); at > 0 {
				updates[fields[0][:at]] = fields[1]
			}
		}
	})
	for i := range apps {
		apps[i].Available = updates[apps[i].ID]
	}
	return apps, err
}

func (dnf) search(ctx context.Context, query string) ([]App, error) {
	output, err := text(ctx, "dnf", "-q", "repoquery", "--latest-limit=1", "--queryformat", "%{name}\t%{version}\t%{summary}\n", "*"+query+"*")
	var apps []App
	each(output, func(line string) {
		if fields := strings.Split(line, "\t"); len(fields) == 3 {
			apps = append(apps, App{ID: fields[0], Name: fields[0], Version: fields[1], Publisher: fields[2], Source: "dnf"})
		}
	})
	return apps, err
}

func (dnf) run(ctx context.Context, operation Operation, app App) error {
	arguments := []string{"-y", map[Operation]string{Install: "install", Update: "upgrade", Remove: "remove"}[operation]}
	if app.ID != "" {
		arguments = append(arguments, app.ID)
	}
	return only(text(ctx, "dnf", arguments...))
}

type flatpak struct{}

func (flatpak) name() string { return "flatpak" }
func (flatpak) whole() bool  { return false }

func (flatpak) installed(ctx context.Context) ([]App, error) {
	output, err := text(ctx, "flatpak", "list", "--app", "--columns=application,name,version,size")
	var apps []App
	each(output, func(line string) {
		fields := strings.Split(line, "\t")
		if len(fields) >= 4 {
			apps = append(apps, App{ID: fields[0], Name: fields[1], Version: fields[2], Size: parseSize(strings.ReplaceAll(fields[3], "\u00a0", " ")), Source: "flatpak"})
		}
	})
	newer, _ := text(ctx, "flatpak", "remote-ls", "--updates", "--app", "--columns=application,version")
	each(newer, func(line string) {
		id, version, _ := strings.Cut(line, "\t")
		for i := range apps {
			if apps[i].ID == strings.TrimSpace(id) {
				if apps[i].Available = strings.TrimSpace(version); apps[i].Available == "" || apps[i].Available == apps[i].Version {
					apps[i].Available = "newer release"
				}
			}
		}
	})
	return apps, err
}

func (flatpak) search(ctx context.Context, query string) ([]App, error) {
	output, err := text(ctx, "flatpak", "search", "--columns=application,name,version,description", "--", query)
	var apps []App
	each(output, func(line string) {
		if fields := strings.Split(line, "\t"); len(fields) == 4 {
			apps = append(apps, App{ID: fields[0], Name: fields[1], Version: fields[2], Publisher: fields[3], Source: "flatpak"})
		}
	})
	return apps, err
}

func (flatpak) run(ctx context.Context, operation Operation, app App) error {
	switch operation {
	case Install:
		return only(text(ctx, "flatpak", "install", "-y", "--noninteractive", "flathub", app.ID))
	case Update:
		arguments := []string{"update", "-y", "--noninteractive"}
		if app.ID != "" {
			arguments = append(arguments, app.ID)
		}
		return only(text(ctx, "flatpak", arguments...))
	}
	return only(text(ctx, "flatpak", "uninstall", "-y", "--noninteractive", app.ID))
}

func homes() []home {
	user, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []home{
		{filepath.Join(user, ".config"), "settings"}, {filepath.Join(user, ".local/share"), "settings"},
		{filepath.Join(user, ".cache"), "cache"}, {filepath.Join(user, ".var/app"), "settings"},
	}
}

// rootOnly says whether this source always needs an administrator. Flatpak asks through polkit by itself.
func rootOnly(source string) bool { return source != "flatpak" }
