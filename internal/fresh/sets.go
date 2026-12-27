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
	{"basics", "Basics", "Browser, archives, video and PDF.", []Pick{
		{"Firefox", "browser", "Mozilla.Firefox", "org.mozilla.firefox", "firefox", "firefox-esr", "firefox"},
		{"Brave", "browser with ad blocking", "Brave.Brave", "com.brave.Browser", "", "", ""},
		{"7-Zip", "archives", "7zip.7zip", "", "7zip", "7zip", "7zip"},
		{"VLC", "video and music", "VideoLAN.VLC", "org.videolan.VLC", "vlc", "vlc", "vlc"},
		{"SumatraPDF", "lightweight PDF", "SumatraPDF.SumatraPDF", "", "", "", ""},
		{"Bitwarden", "password manager", "Bitwarden.Bitwarden", "com.bitwarden.desktop", "bitwarden", "", ""},
	}},
	{"games", "Games", "Game stores, voice chat and recording.", []Pick{
		{"Steam", "", "Valve.Steam", "com.valvesoftware.Steam", "steam", "", "steam"},
		{"Epic Games Launcher", "", "EpicGames.EpicGamesLauncher", "", "", "", ""},
		{"Heroic", "Epic, GOG and Amazon in one", "HeroicGamesLauncher.HeroicGamesLauncher", "com.heroicgameslauncher.hgl", "", "", ""},
		{"Discord", "voice chat", "Discord.Discord", "com.discordapp.Discord", "discord", "", ""},
		{"OBS Studio", "recording and streaming", "OBSProject.OBSStudio", "com.obsproject.Studio", "obs-studio", "obs-studio", "obs-studio"},
		{"Prism Launcher", "Minecraft Java with mods", "PrismLauncher.PrismLauncher", "org.prismlauncher.PrismLauncher", "prismlauncher", "", ""},
		{"Visual C++ x64", "most games need it", "Microsoft.VCRedist.2015+.x64", "", "", "", ""},
		{"Visual C++ x86", "for older games", "Microsoft.VCRedist.2015+.x86", "", "", "", ""},
	}},
	{"work", "Work", "Documents, mail and meetings.", []Pick{
		{"LibreOffice", "documents and spreadsheets", "TheDocumentFoundation.LibreOffice", "org.libreoffice.LibreOffice", "libreoffice-fresh", "libreoffice", "libreoffice"},
		{"Thunderbird", "mail", "Mozilla.Thunderbird", "org.mozilla.Thunderbird", "thunderbird", "thunderbird", "thunderbird"},
		{"Zoom", "meetings", "Zoom.Zoom", "us.zoom.Zoom", "", "", ""},
		{"Notepad++", "notes and text files", "Notepad++.Notepad++", "", "", "", ""},
		{"ShareX", "screenshots", "ShareX.ShareX", "", "", "", ""},
	}},
	{"code", "Coding", "An editor, Git and popular languages.", []Pick{
		{"Visual Studio Code", "editor", "Microsoft.VisualStudioCode", "com.visualstudio.code", "code", "", ""},
		{"Git", "", "Git.Git", "", "git", "git", "git"},
		{"Windows Terminal", "", "Microsoft.WindowsTerminal", "", "", "", ""},
		{"Python 3", "", "Python.Python.3.13", "", "python", "python3", "python3"},
		{"Node.js LTS", "", "OpenJS.NodeJS.LTS", "", "nodejs-lts-krypton", "nodejs", "nodejs"},
		{"Go", "", "GoLang.Go", "", "go", "golang", "golang"},
		{"Docker", "containers", "Docker.DockerDesktop", "", "docker", "docker.io", "moby-engine"},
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
