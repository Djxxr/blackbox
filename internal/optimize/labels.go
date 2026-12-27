package optimize

import (
	"path/filepath"
	"strings"
)

// Kind mówi, czyje jest miejsce na dysku. Od tego zależy, co wolno z nim zrobić.
type Kind string

const (
	Unknown Kind = ""
	System  Kind = "system"  // część systemu, nie da się jej stąd ruszyć
	Program Kind = "program" // zainstalowany program albo gra; usuwa się je tam, skąd przyszły
	Data    Kind = "data"    // ustawienia i dane programu
	Cache   Kind = "cache"   // program zrobi albo pobierze to od nowa
	Yours   Kind = "yours"   // pliki człowieka
	Hub     Kind = "hub"     // wspólny folder wielu rzeczy, np. AppData
)

// Label opisuje jedno miejsce. Puste Note znaczy, że nie ma nic pewnego do powiedzenia poza rodzajem.
type Label struct {
	Kind   Kind   `json:"kind"`
	Note   string `json:"note,omitempty"`
	Link   string `json:"link,omitempty"` // gdzie załatwia się to jak trzeba
	Action string `json:"action,omitempty"`
}

// locked: tego nie rusza przycisk w Storage, tylko deinstalator albo system.
func (l Label) locked() bool { return l.Kind == System || l.Kind == Program || l.Kind == Hub }

// spare to cache, który można oddać. Close to programy, które trzeba najpierw zamknąć.
type spare struct {
	id, title, note string
	close           []string
}

const (
	shaderNote  = "Gotowe shadery. Gry zrobią je od nowa, więc przy pierwszym uruchomieniu mogą się przycinać."
	webNote     = "Pobrane strony i obrazki. Program ściągnie je od nowa. Logowania i ustawienia zostają."
	packageNote = "Pobrane paczki. Narzędzie ściągnie je od nowa, gdy będą potrzebne."
)

// labels to wszystko, co wiadomo o miejscach na dysku. Klucze to całe ścieżki, na Windowsie małymi literami.
type labels struct {
	exact    map[string]Label
	children map[string]Label // to, co leży bezpośrednio w środku
	spares   map[string]spare
	webs     []string // w tych katalogach cache Chromium poznaje się po nazwie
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

// spare dodaje cache. Ścieżka może mieć gwiazdkę, bo część nazw jest losowa.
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
	// Nazwy, których używa tylko Chromium, czyli przeglądarki i programy z nich zrobione.
	webCaches = map[string]bool{"cache_data": true, "code cache": true, "gpucache": true, "grshadercache": true, "graphitedawncache": true, "dawngraphitecache": true, "dawnwebgpucache": true}
	// Przez te katalogi idzie się w górę, żeby znaleźć nazwę programu.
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
	name, _, _ := strings.Cut(filepath.Base(owner), "_") // pakiety ze Store mają po podkreśleniu losową końcówkę
	one := spare{id: "web:" + strings.ToLower(name), title: name, note: webNote, close: []string{name + ".exe", name}}
	if known, ok := webNames[strings.ToLower(name)]; ok {
		one.title, one.close = known.title, append(one.close, known.close)
	}
	return one
}

// of opisuje miejsce, wiedząc, w czym leży. Drugi wynik jest prawdziwy tylko dla samego katalogu cache, a nie jego środka.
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
			return Label{Kind: Data, Note: "Ustawienia i dane programu."}, nil
		}
		return label, nil
	}
	// Biblioteka Steama może leżeć na dowolnym dysku i mieć dowolną nazwę, ale w środku zawsze wygląda tak samo.
	name, over := strings.ToLower(filepath.Base(path)), strings.ToLower(filepath.Base(parent))
	switch {
	case over == "common" && strings.EqualFold(filepath.Base(filepath.Dir(parent)), "steamapps"):
		return Label{Kind: Program, Note: "Gra ze Steama. Odinstaluj ją w Steamie, wtedy zniknie cała i Steam będzie o tym wiedział."}, nil
	case over == "steamapps" && name == "shadercache":
		one := spare{"steam-shaders", "Steam, shadery", shaderNote, []string{"steam.exe", "steam"}}
		return Label{Kind: Cache, Note: one.note}, &one
	case over == "steamapps" && name == "workshop":
		return Label{Kind: Data, Note: "Mody ze Steam Workshop. Steam pobierze je od nowa, dopóki je subskrybujesz."}, nil
	case name == "steamapps" || over == "steamapps" && name == "common":
		return Label{Kind: Hub}, nil
	}
	if above.Kind == Hub {
		return Label{}, nil
	}
	return Label{Kind: above.Kind}, nil
}

// windowsLayout to katalogi, od których zależą opisy na Windowsie.
type windowsLayout struct {
	root, windows, programs, programs86, shared, home, local, roaming string
	volumes                                                           []string
}

var programLabel = Label{Kind: Program, Note: "Zainstalowany program. Usuń go w Apps, bo sam folder to nie wszystko.", Link: "#apps/installed", Action: "Znajdź w Apps"}

func windowsLabels(at windowsLayout) *labels {
	l := newLabels()
	in := filepath.Join
	low := in(filepath.Dir(at.local), "LocalLow")
	data := Label{Kind: Data, Note: "Dane programu: ustawienia, zapisy, konta. Bez nich program zacznie od zera albo przestanie działać."}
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
	l.set(Label{Kind: System, Note: "Programy z Microsoft Store. Usuwa się je w Apps.", Link: "#apps/installed", Action: "Znajdź w Apps"}, in(at.programs, "WindowsApps"))
	l.set(Label{Kind: System, Note: "Instalatory, bez których nie da się odinstalować ani naprawić części programów."}, in(at.shared, "Package Cache"))
	l.set(Label{Kind: System, Note: "Pliki systemu i stare aktualizacje. Bezpiecznie zmniejsza go Maintenance.", Link: "#optimize/maintenance", Action: "Otwórz Maintenance"}, in(at.windows, "WinSxS"))
	l.set(Label{Kind: System, Note: "Poprzednia wersja Windowsa, na wypadek powrotu do niej. Usuwa ją sam Windows, zwykle po 10 dniach.", Link: "ms-settings:storagesense", Action: "Otwórz ustawienia pamięci"}, at.root+"Windows.old")
	l.set(Label{Kind: System, Note: "Zapis RAM-u dla hibernacji i Fast Startup. Znika po wyłączeniu hibernacji.", Link: "#optimize/tuning", Action: "Otwórz Tuning"}, at.root+"hiberfil.sys")
	for _, volume := range at.volumes {
		l.set(Label{Kind: System, Note: "Pamięć na wypadek, gdy zabraknie RAM-u. Zostaw ją Windowsowi."}, volume+"pagefile.sys", volume+"swapfile.sys")
		l.set(Label{Kind: System, Note: "Punkty przywracania systemu."}, volume+"System Volume Information")
		l.set(Label{Kind: System, Note: "Kosz. Opróżnisz go wyżej na tej stronie."}, volume+"$Recycle.Bin")
	}
	l.set(Label{Kind: Data, Note: "Całe systemy Linux razem z Twoimi plikami. Usuwa je komenda „wsl --unregister”, a nie kosz."}, in(at.local, "wsl"))
	l.set(Label{Kind: Data, Note: "Obrazy i dane Dockera. Zwalnia je „docker system prune”."}, in(at.local, "Docker"))
	if windowsPackages, _ := filepath.Glob(in(at.local, "Packages", "Microsoft*Windows*")); windowsPackages != nil {
		l.set(system, windowsPackages...)
	}

	l.webs = []string{at.local, at.roaming}
	l.spare(spare{"nvidia-shaders", "NVIDIA, shadery", shaderNote, nil}, in(at.local, "NVIDIA", "DXCache"), in(at.local, "NVIDIA", "GLCache"), in(low, "NVIDIA", "PerDriverVersion", "DXCache"))
	l.spare(spare{"amd-shaders", "AMD, shadery", shaderNote, nil}, in(at.local, "AMD", "DxCache"), in(at.local, "AMD", "DxcCache"), in(at.local, "AMD", "VkCache"), in(at.local, "AMD", "GLCache"))
	l.spare(spare{"d3d-shaders", "DirectX, shadery", shaderNote, nil}, in(at.local, "D3DSCache"))
	fivem := in(at.local, "FiveM", "FiveM.app", "data")
	l.spare(spare{"fivem", "FiveM, pliki serwerów", "Pojazdy, mapy i skrypty z odwiedzonych serwerów. Pobiorą się przy następnym wejściu, więc pierwsze ładowanie potrwa dłużej.", []string{"FiveM.exe"}},
		in(fivem, "server-cache-priv"), in(fivem, "cache", "browser"), in(fivem, "cache", "subprocess"))
	l.spare(spare{"spotify", "Spotify, odtworzone utwory", "Kopie muzyki, która już leciała. Spotify ściągnie je od nowa. Playlisty i konto zostają.", []string{"Spotify.exe"}},
		in(at.local, "Packages", "SpotifyAB.SpotifyMusic_*", "LocalCache", "Spotify", "Data"), in(at.local, "Spotify", "Data"))
	l.spare(spare{"firefox", "Firefox", webNote, []string{"firefox.exe"}}, in(at.local, "Mozilla", "Firefox", "Profiles", "*", "cache2"))
	l.spare(spare{"npm", "npm", packageNote, nil}, in(at.local, "npm-cache", "_cacache"))
	l.spare(spare{"pip", "pip", packageNote, nil}, in(at.local, "pip", "cache"))
	l.spare(spare{"yarn", "Yarn", packageNote, nil}, in(at.local, "Yarn", "Cache"))
	l.spare(spare{"go", "Go", "Skompilowane kawałki programów. Następna kompilacja potrwa dłużej.", nil}, in(at.local, "go-build"))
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
	l.set(Label{Kind: System, Note: "Dziennik, paczki i dane usług. Część zwalnia Maintenance.", Link: "#optimize/maintenance", Action: "Otwórz Maintenance"}, "/var")
	l.set(Label{Kind: Hub}, "/", "/home", "/opt", "/mnt", "/media", home, cache, in(home, ".config"), in(home, ".local"), in(home, ".local", "share"), in(home, ".var"), in(home, ".var", "app"))
	l.inside(Label{Kind: Program, Note: "Program zainstalowany poza menedżerem pakietów. Usuń go w ten sam sposób, w jaki został zainstalowany."}, "/opt")
	data := Label{Kind: Data, Note: "Dane programu: ustawienia, zapisy, konta. Bez nich program zacznie od zera albo przestanie działać."}
	l.inside(data, in(home, ".config"), in(home, ".local", "share"), in(home, ".var", "app"))
	l.inside(Label{Kind: Yours}, home)
	l.set(Label{Kind: System, Note: "Kosz. Opróżnisz go wyżej na tej stronie."}, in(home, ".local", "share", "Trash"))
	l.webs = []string{cache, in(home, ".config"), in(home, ".var", "app")}
	// Wszystko w ~/.cache jest z definicji do odtworzenia (XDG Base Directory).
	if entries, err := filepath.Glob(in(cache, "*")); err == nil {
		for _, path := range entries {
			name := filepath.Base(path)
			l.spare(spare{"cache:" + name, name, "Cache programu. Zrobi albo pobierze go od nowa.", []string{name}}, path)
		}
	}
	l.spare(spare{"npm", "npm", packageNote, nil}, in(home, ".npm", "_cacache"))
	l.spare(spare{"gradle", "Gradle", packageNote, []string{"java"}}, in(home, ".gradle", "caches"))
	l.spare(spare{"cargo", "Cargo", packageNote, nil}, in(home, ".cargo", "registry", "cache"))
	return l
}
