package fresh

import "blackbox/internal/apps"

// Pick to program z zestawu startowego, z nazwami w różnych menedżerach pakietów.
type Pick struct {
	Name    string `json:"name"`
	Note    string `json:"note"`
	winget  string
	flatpak string
	pacman  string
	apt     string
	dnf     string
}

// Set to gotowy zestaw. To tylko propozycja, każdą pozycję da się odznaczyć.
type Set struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Note  string `json:"note"`
	picks []Pick
}

var sets = []Set{
	{"basics", "Podstawy", "Przeglądarka, archiwa, filmy i PDF.", []Pick{
		{"Firefox", "przeglądarka", "Mozilla.Firefox", "org.mozilla.firefox", "firefox", "firefox-esr", "firefox"},
		{"Brave", "przeglądarka z blokowaniem reklam", "Brave.Brave", "com.brave.Browser", "", "", ""},
		{"7-Zip", "archiwa", "7zip.7zip", "", "7zip", "7zip", "7zip"},
		{"VLC", "filmy i muzyka", "VideoLAN.VLC", "org.videolan.VLC", "vlc", "vlc", "vlc"},
		{"SumatraPDF", "lekkie PDF", "SumatraPDF.SumatraPDF", "", "", "", ""},
		{"Bitwarden", "menedżer haseł", "Bitwarden.Bitwarden", "com.bitwarden.desktop", "bitwarden", "", ""},
	}},
	{"games", "Gry", "Sklepy z grami, rozmowy i nagrywanie.", []Pick{
		{"Steam", "", "Valve.Steam", "com.valvesoftware.Steam", "steam", "", "steam"},
		{"Epic Games Launcher", "", "EpicGames.EpicGamesLauncher", "", "", "", ""},
		{"Heroic", "Epic, GOG i Amazon w jednym", "HeroicGamesLauncher.HeroicGamesLauncher", "com.heroicgameslauncher.hgl", "", "", ""},
		{"Discord", "rozmowy", "Discord.Discord", "com.discordapp.Discord", "discord", "", ""},
		{"OBS Studio", "nagrywanie i stream", "OBSProject.OBSStudio", "com.obsproject.Studio", "obs-studio", "obs-studio", "obs-studio"},
		{"Prism Launcher", "Minecraft Java z modami", "PrismLauncher.PrismLauncher", "org.prismlauncher.PrismLauncher", "prismlauncher", "", ""},
		{"Visual C++ x64", "potrzebuje go większość gier", "Microsoft.VCRedist.2015+.x64", "", "", "", ""},
		{"Visual C++ x86", "dla starszych gier", "Microsoft.VCRedist.2015+.x86", "", "", "", ""},
	}},
	{"work", "Praca", "Dokumenty, poczta i spotkania.", []Pick{
		{"LibreOffice", "dokumenty i arkusze", "TheDocumentFoundation.LibreOffice", "org.libreoffice.LibreOffice", "libreoffice-fresh", "libreoffice", "libreoffice"},
		{"Thunderbird", "poczta", "Mozilla.Thunderbird", "org.mozilla.Thunderbird", "thunderbird", "thunderbird", "thunderbird"},
		{"Zoom", "spotkania", "Zoom.Zoom", "us.zoom.Zoom", "", "", ""},
		{"Notepad++", "notatki i pliki tekstowe", "Notepad++.Notepad++", "", "", "", ""},
		{"ShareX", "zrzuty ekranu", "ShareX.ShareX", "", "", "", ""},
	}},
	{"code", "Programowanie", "Edytor, Git i popularne języki.", []Pick{
		{"Visual Studio Code", "edytor", "Microsoft.VisualStudioCode", "com.visualstudio.code", "code", "", ""},
		{"Git", "", "Git.Git", "", "git", "git", "git"},
		{"Windows Terminal", "", "Microsoft.WindowsTerminal", "", "", "", ""},
		{"Python 3", "", "Python.Python.3.13", "", "python", "python3", "python3"},
		{"Node.js LTS", "", "OpenJS.NodeJS.LTS", "", "nodejs-lts-krypton", "nodejs", "nodejs"},
		{"Go", "", "GoLang.Go", "", "go", "golang", "golang"},
		{"Docker", "kontenery", "Docker.DockerDesktop", "", "docker", "docker.io", "moby-engine"},
	}},
}

// SetView to zestaw z programami, które da się zainstalować na tym systemie.
type SetView struct {
	Set
	Apps []SetApp `json:"apps"`
}

type SetApp struct {
	App  apps.App `json:"app"`
	Note string   `json:"note"`
}

// Sets dopasowuje zestawy do menedżerów pakietów, które tu działają. Flatpak ma pierwszeństwo tylko tam,
// gdzie dystrybucja programu nie ma.
func Sets(managers []string) []SetView {
	views := []SetView{}
	for _, set := range sets {
		view := SetView{Set: set, Apps: []SetApp{}}
		for _, pick := range set.picks {
			for _, manager := range managers {
				id := map[string]string{"winget": pick.winget, "flatpak": pick.flatpak, "pacman": pick.pacman, "apt": pick.apt, "dnf": pick.dnf}[manager]
				if id != "" {
					view.Apps = append(view.Apps, SetApp{apps.App{ID: id, Name: pick.Name, Source: manager}, pick.Note})
					break
				}
			}
		}
		if len(view.Apps) > 0 {
			views = append(views, view)
		}
	}
	return views
}
