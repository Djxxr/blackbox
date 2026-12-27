package optimize

import (
	"path/filepath"
	"strings"
)

// Kind says whose a place on the disk is. What may be done with it depends on that.
type Kind string

const (
	Unknown Kind = ""
	System  Kind = "system"  // part of the system, can't be touched from here
	Program Kind = "program" // an installed program or game; they are removed where they came from
	Data    Kind = "data"    // settings and data of a program
	Cache   Kind = "cache"   // the program will make or download this again
	Yours   Kind = "yours"   // a person's files
	Hub     Kind = "hub"     // a shared folder of many things, e.g. AppData
)

// Label describes one place. An empty Note means there is nothing certain to say apart from the kind.
type Label struct {
	Kind   Kind   `json:"kind"`
	Note   string `json:"note,omitempty"`
	Link   string `json:"link,omitempty"` // where this is properly taken care of
	Action string `json:"action,omitempty"`
}

// locked: the button in Storage doesn't touch this, only the uninstaller or the system does.
func (l Label) locked() bool { return l.Kind == System || l.Kind == Program || l.Kind == Hub }

// spare is a cache that can be given up. Close is the programs that have to be closed first.
type spare struct {
	id, title, note string
	close           []string
}

const (
	shaderNote  = "Compiled shaders. Games will make them again, so they may stutter on the first launch."
	webNote     = "Downloaded pages and images. The program will download them again. Logins and settings stay."
	packageNote = "Downloaded packages. The tool downloads them again when needed."
)

// labels is everything known about places on the disk. The keys are whole paths, in lower case on Windows.
type labels struct {
	exact    map[string]Label
	children map[string]Label // what lies directly inside
	spares   map[string]spare
	webs     []string // in these folders a Chromium cache is recognized by its name
}

func newLabels() *labels {
	return &labels{exact: map[string]Label{}, children: map[string]Label{}, spares: map[string]spare{}}
}

func fold(path string) string {
	if caseless {
		return strings.ToLower(path)
	}
	return path
}

func (l *labels) set(label Label, paths ...string) {
	for _, path := range paths {
		if path != "" && filepath.IsAbs(path) {
			l.exact[fold(filepath.Clean(path))] = label
		}
	}
}

func (l *labels) inside(label Label, paths ...string) {
	for _, path := range paths {
		if path != "" && filepath.IsAbs(path) {
			l.children[fold(filepath.Clean(path))] = label
		}
	}
}

// spare adds a cache. The path may contain an asterisk, because part of the names is random.
func (l *labels) spare(one spare, patterns ...string) {
	for _, pattern := range patterns {
		if !filepath.IsAbs(pattern) {
			continue
		}
		found := []string{pattern}
		if strings.Contains(pattern, "*") {
			found, _ = filepath.Glob(pattern)
		}
		for _, path := range found {
			l.spares[fold(filepath.Clean(path))] = one
		}
	}
}

var (
	// Names used only by Chromium, that is browsers and programs made from them.
	webCaches = map[string]bool{"cache_data": true, "code cache": true, "gpucache": true, "grshadercache": true, "graphitedawncache": true, "dawngraphitecache": true, "dawnwebgpucache": true}
	// We go up through these folders to find the name of the program.
	webInside = map[string]bool{"cache": true, "default": true, "user data": true, "network": true, "partitions": true, "ebwebview": true, "snapshots": true, "localcache": true, "browser": true, "htmlcache": true, "roaming": true, "local": true}
	webNames  = map[string]struct{ title, close string }{
		"brave-browser": {"Brave", "brave.exe"}, "chrome": {"Chrome", "chrome.exe"}, "edge": {"Edge", "msedge.exe"}, "discord": {"Discord", "Discord.exe"},
		"code": {"Visual Studio Code", "Code.exe"}, "cursor": {"Cursor", "Cursor.exe"},
	}
)

func web(path string) spare {
	owner := filepath.Dir(path)
	for {
		name := strings.ToLower(filepath.Base(owner))
		if parent := filepath.Dir(owner); parent == owner || !webInside[name] && !strings.HasPrefix(name, "profile ") && !strings.HasPrefix(filepath.Base(parent), "Partitions") {
			break
		} else {
			owner = parent
		}
	}
	name, _, _ := strings.Cut(filepath.Base(owner), "_") // packages from the Store have a random ending after the underscore
	one := spare{id: "web:" + strings.ToLower(name), title: name, note: webNote, close: []string{name + ".exe", name}}
	if known, ok := webNames[strings.ToLower(name)]; ok {
		one.title, one.close = known.title, append(one.close, known.close)
	}
	return one
}

// of describes a place knowing what it lies in. The second result is true only for the cache folder itself, not its inside.
func (l *labels) of(path string, above Label) (Label, *spare) {
	if above.Kind == System || above.Kind == Cache {
		return Label{Kind: above.Kind}, nil
	}
	key := fold(path)
	if one, ok := l.spares[key]; ok {
		return Label{Kind: Cache, Note: one.note}, &one
	}
	if label, ok := l.exact[key]; ok {
		return label, nil
	}
	if webCaches[strings.ToLower(filepath.Base(path))] {
		for _, root := range l.webs {
			if inside(root, path) {
				one := web(path)
				return Label{Kind: Cache, Note: one.note}, &one
			}
		}
	}
	parent := filepath.Dir(path)
	if label, ok := l.children[fold(parent)]; ok {
		if label.Kind == Yours && strings.HasPrefix(filepath.Base(path), ".") { // .vscode, .ssh i podobne
			return Label{Kind: Data, Note: "Program settings and data."}, nil
		}
		return label, nil
	}
	// A Steam library may lie on any disk and have any name, but it always looks the same inside.
	name, over := strings.ToLower(filepath.Base(path)), strings.ToLower(filepath.Base(parent))
	switch {
	case over == "common" && strings.EqualFold(filepath.Base(filepath.Dir(parent)), "steamapps"):
		return Label{Kind: Program, Note: "A Steam game. Uninstall it in Steam, so all of it goes and Steam knows about it."}, nil
	case over == "steamapps" && name == "shadercache":
		one := spare{"steam-shaders", "Steam, shaders", shaderNote, []string{"steam.exe", "steam"}}
		return Label{Kind: Cache, Note: one.note}, &one
	case over == "steamapps" && name == "workshop":
		return Label{Kind: Data, Note: "Steam Workshop mods. Steam downloads them again as long as you are subscribed."}, nil
	case name == "steamapps" || over == "steamapps" && name == "common":
		return Label{Kind: Hub}, nil
	}
	if above.Kind == Hub {
		return Label{}, nil
	}
	return Label{Kind: above.Kind}, nil
}

// windowsLayout is the folders the descriptions on Windows depend on.
type windowsLayout struct {
	root, windows, programs, programs86, shared, home, local, roaming string
	volumes                                                           []string
}

var programLabel = Label{Kind: Program, Note: "An installed program. Remove it in Apps, because the folder alone isn't all of it.", Link: "#apps/installed", Action: "Find in Apps"}

func windowsLabels(at windowsLayout) *labels {
	l := newLabels()
	in := filepath.Join
	low := in(filepath.Dir(at.local), "LocalLow")
	data := Label{Kind: Data, Note: "Program data: settings, saves, accounts. Without it the program starts from scratch or stops working."}
	system := Label{Kind: System}

	l.set(Label{Kind: Hub}, append([]string{at.programs, at.programs86, at.shared, filepath.Dir(at.home), at.home, filepath.Dir(at.local), at.local, at.roaming, low,
		in(at.local, "Packages"), in(at.local, "Programs"), in(at.local, "Microsoft"), in(at.roaming, "Microsoft")}, at.volumes...)...)
	l.inside(programLabel, at.programs, at.programs86, in(at.local, "Programs"))
	l.inside(data, at.shared, at.local, low, at.roaming, in(at.local, "Packages"), in(at.local, "Microsoft"), in(at.roaming, "Microsoft"))
	l.inside(Label{Kind: Yours}, at.home)

	l.set(system, at.windows, in(at.shared, "Microsoft"), in(at.local, "Microsoft", "Windows"), in(at.local, "Microsoft", "WindowsApps"), in(at.roaming, "Microsoft", "Windows"), in(at.shared, "Packages"),
		at.root+"Recovery", at.root+"Boot", at.root+"EFI", at.root+"PerfLogs", at.root+"$WinREAgent", at.root+"$SysReset")
	for _, base := range []string{at.programs, at.programs86} {
		for _, name := range []string{"Common Files", "WindowsApps", "ModifiableWindowsApps", "WindowsPowerShell", "Internet Explorer", "Windows Defender", "Windows Defender Advanced Threat Protection", "Windows Mail",
			"Windows Media Player", "Windows NT", "Windows Photo Viewer", "Windows Portable Devices", "Windows Security", "Windows Sidebar"} {
			l.set(system, in(base, name))
		}
	}
	l.set(Label{Kind: System, Note: "Microsoft Store programs. They are removed in Apps.", Link: "#apps/installed", Action: "Find in Apps"}, in(at.programs, "WindowsApps"))
	l.set(Label{Kind: System, Note: "Installers some programs need to be uninstalled or repaired."}, in(at.shared, "Package Cache"))
	l.set(Label{Kind: System, Note: "System files and old updates. Maintenance shrinks it safely.", Link: "#optimize/maintenance", Action: "Open Maintenance"}, in(at.windows, "WinSxS"))
	l.set(Label{Kind: System, Note: "The previous version of Windows, in case you want to go back. Windows removes it by itself, usually after 10 days.", Link: "ms-settings:storagesense", Action: "Open storage settings"}, at.root+"Windows.old")
	l.set(Label{Kind: System, Note: "A copy of RAM for hibernation and Fast Startup. It goes away when hibernation is off.", Link: "#optimize/tuning", Action: "Open Tuning"}, at.root+"hiberfil.sys")
	for _, volume := range at.volumes {
		l.set(Label{Kind: System, Note: "Memory for when RAM runs out. Leave it to Windows."}, volume+"pagefile.sys", volume+"swapfile.sys")
		l.set(Label{Kind: System, Note: "System restore points."}, volume+"System Volume Information")
		l.set(Label{Kind: System, Note: "The bin. You can empty it higher up on this page."}, volume+"$Recycle.Bin")
	}
	l.set(Label{Kind: Data, Note: "Whole Linux systems together with your files. The “wsl --unregister” command removes them, not the bin."}, in(at.local, "wsl"))
	l.set(Label{Kind: Data, Note: "Docker images and data. “docker system prune” frees them."}, in(at.local, "Docker"))
	if windowsPackages, _ := filepath.Glob(in(at.local, "Packages", "Microsoft*Windows*")); windowsPackages != nil {
		l.set(system, windowsPackages...)
	}

	l.webs = []string{at.local, at.roaming}
	l.spare(spare{"nvidia-shaders", "NVIDIA, shaders", shaderNote, nil}, in(at.local, "NVIDIA", "DXCache"), in(at.local, "NVIDIA", "GLCache"), in(low, "NVIDIA", "PerDriverVersion", "DXCache"))
	l.spare(spare{"amd-shaders", "AMD, shaders", shaderNote, nil}, in(at.local, "AMD", "DxCache"), in(at.local, "AMD", "DxcCache"), in(at.local, "AMD", "VkCache"), in(at.local, "AMD", "GLCache"))
	l.spare(spare{"d3d-shaders", "DirectX, shaders", shaderNote, nil}, in(at.local, "D3DSCache"))
	fivem := in(at.local, "FiveM", "FiveM.app", "data")
	l.spare(spare{"fivem", "FiveM, server files", "Vehicles, maps and scripts from servers you visited. They download again on the next visit, so the first loading takes longer.", []string{"FiveM.exe"}},
		in(fivem, "server-cache-priv"), in(fivem, "cache", "browser"), in(fivem, "cache", "subprocess"))
	l.spare(spare{"spotify", "Spotify, played tracks", "Copies of music that has already been played. Spotify will download them again. Playlists and the account stay.", []string{"Spotify.exe"}},
		in(at.local, "Packages", "SpotifyAB.SpotifyMusic_*", "LocalCache", "Spotify", "Data"), in(at.local, "Spotify", "Data"))
	l.spare(spare{"firefox", "Firefox", webNote, []string{"firefox.exe"}}, in(at.local, "Mozilla", "Firefox", "Profiles", "*", "cache2"))
	l.spare(spare{"npm", "npm", packageNote, nil}, in(at.local, "npm-cache", "_cacache"))
	l.spare(spare{"pip", "pip", packageNote, nil}, in(at.local, "pip", "cache"))
	l.spare(spare{"yarn", "Yarn", packageNote, nil}, in(at.local, "Yarn", "Cache"))
	l.spare(spare{"go", "Go", "Compiled pieces of programs. The next build will take longer.", nil}, in(at.local, "go-build"))
	l.spare(spare{"gradle", "Gradle", packageNote, []string{"java.exe"}}, in(at.home, ".gradle", "caches"))
	return l
}

func linuxLabels(home, cache string) *labels {
	l := newLabels()
	in := filepath.Join
	system := Label{Kind: System}
	for _, name := range []string{"usr", "etc", "boot", "efi", "var", "bin", "sbin", "lib", "lib64", "proc", "sys", "dev", "run", "nix", "snap", "swapfile"} {
		l.set(system, "/"+name)
	}
	l.set(Label{Kind: System, Note: "Logs, packages and service data. Maintenance frees some of it.", Link: "#optimize/maintenance", Action: "Open Maintenance"}, "/var")
	l.set(Label{Kind: Hub}, "/", "/home", "/opt", "/mnt", "/media", home, cache, in(home, ".config"), in(home, ".local"), in(home, ".local", "share"), in(home, ".var"), in(home, ".var", "app"))
	l.inside(Label{Kind: Program, Note: "A program installed outside the package manager. Remove it the same way it was installed."}, "/opt")
	data := Label{Kind: Data, Note: "Program data: settings, saves, accounts. Without it the program starts from scratch or stops working."}
	l.inside(data, in(home, ".config"), in(home, ".local", "share"), in(home, ".var", "app"))
	l.inside(Label{Kind: Yours}, home)
	l.set(Label{Kind: System, Note: "The bin. You can empty it higher up on this page."}, in(home, ".local", "share", "Trash"))
	l.webs = []string{cache, in(home, ".config"), in(home, ".var", "app")}
	// Everything in ~/.cache can be made again by definition (XDG Base Directory).
	if entries, err := filepath.Glob(in(cache, "*")); err == nil {
		for _, path := range entries {
			name := filepath.Base(path)
			l.spare(spare{"cache:" + name, name, "A program's cache. It will make or download it again.", []string{name}}, path)
		}
	}
	l.spare(spare{"npm", "npm", packageNote, nil}, in(home, ".npm", "_cacache"))
	l.spare(spare{"gradle", "Gradle", packageNote, []string{"java"}}, in(home, ".gradle", "caches"))
	l.spare(spare{"cargo", "Cargo", packageNote, nil}, in(home, ".cargo", "registry", "cache"))
	return l
}
