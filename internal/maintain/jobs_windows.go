package maintain

import (
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	getSystemDirectory  = kernel32.NewProc("GetSystemDirectoryW")
	getWindowsDirectory = kernel32.NewProc("GetSystemWindowsDirectoryW")
)

func directory(call *syscall.LazyProc) string {
	var path [syscall.MAX_PATH]uint16
	call.Call(uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	return syscall.UTF16ToString(path[:])
}

// Pełne ścieżki do system32 są konieczne: proces działa z prawami administratora,
// więc nie może szukać narzędzi w katalogach, do których pisze zwykłe konto.
func jobs() []Job {
	system := directory(getSystemDirectory)
	drive := filepath.VolumeName(directory(getWindowsDirectory))
	tool := func(name string) string { return filepath.Join(system, name) }
	return []Job{
		{ID: "disk", Kind: Check, Title: "Sprawdź system plików", Took: "od minuty do kilkunastu", Tool: "chkdsk " + drive + " /scan",
			Note:    "Szuka błędów na dysku " + drive + " bez restartu. Drobne naprawia od razu, a przy większych powie, że potrzebny jest restart.",
			program: tool("chkdsk.exe"), arguments: []string{drive, "/scan"},
			verdict: func(code int, _ string) string {
				switch code {
				case 0:
					return "System plików jest w porządku."
				case 1:
					return "Były błędy i zostały naprawione."
				}
				return "chkdsk znalazł coś, czego nie naprawi bez restartu. Szczegóły są niżej."
			}},
		{ID: "files", Kind: Check, Title: "Sprawdź pliki Windowsa", Took: "od 3 do 15 minut", Tool: "sfc /verifyonly",
			Note:    "Porównuje pliki systemu z oryginałami. Niczego nie zmienia. Dobry pierwszy krok po Blue Screen.",
			program: tool("sfc.exe"), arguments: []string{"/verifyonly"}, verdict: integrity},
		{ID: "image", Kind: Check, Title: "Sprawdź zapas plików Windowsa", Took: "od 2 do 10 minut", Tool: "DISM /ScanHealth",
			Note:    "Z tego zapasu sfc bierze zdrowe pliki do naprawy. Niczego nie zmienia.",
			program: tool("Dism.exe"), arguments: []string{"/Online", "/English", "/Cleanup-Image", "/ScanHealth"},
			verdict: func(_ int, text string) string {
				switch {
				case strings.Contains(text, "No component store corruption detected"):
					return "Zapas jest cały."
				case strings.Contains(text, "component store is repairable"):
					return "Zapas jest uszkodzony, ale da się go naprawić. Użyj naprawy poniżej."
				}
				return ""
			}},
		{ID: "image-repair", Kind: Repair, Title: "Napraw zapas plików Windowsa", Took: "od 5 do 30 minut", Tool: "DISM /RestoreHealth",
			Note:    "Pobiera brakujące pliki z Windows Update. Zrób to przed sfc, jeśli sprawdzenie coś znalazło.",
			program: tool("Dism.exe"), arguments: []string{"/Online", "/English", "/Cleanup-Image", "/RestoreHealth"},
			verdict: func(code int, text string) string {
				if code == 0 && strings.Contains(text, "completed successfully") {
					return "Zapas jest cały."
				}
				return "Naprawa się nie udała. Szczegóły są niżej."
			}},
		{ID: "files-repair", Kind: Repair, Title: "Napraw pliki Windowsa", Took: "od 5 do 20 minut", Tool: "sfc /scannow",
			Note:    "Uszkodzone pliki systemu podmienia na oryginalne. Twoich plików nie dotyka.",
			program: tool("sfc.exe"), arguments: []string{"/scannow"}, verdict: integrity},
		{ID: "trim", Kind: Tidy, Title: "Zoptymalizuj dysk systemowy", Took: "zwykle poniżej minuty na SSD", Tool: "defrag " + drive + " /O",
			Note:    "Na SSD robi TRIM, a na HDD defragmentację. Windows zwykle robi to sam raz w tygodniu.",
			program: tool("defrag.exe"), arguments: []string{drive, "/O"}, verdict: plain("Gotowe.", "Windows nie dokończył optymalizacji. Szczegóły są niżej.")},
		{ID: "components", Kind: Tidy, Title: "Usuń stare wersje aktualizacji", Took: "od kilku do 30 minut", Tool: "DISM /StartComponentCleanup",
			Note:    "Zmniejsza folder WinSxS w bezpieczny sposób. Zwykle odzyskuje od kilkuset MB do paru GB. Starszych aktualizacji nie da się potem odinstalować.",
			program: tool("Dism.exe"), arguments: []string{"/Online", "/English", "/Cleanup-Image", "/StartComponentCleanup"}, verdict: plain("Gotowe.", "Sprzątanie się nie udało. Szczegóły są niżej.")},
		{ID: "dns", Kind: Tidy, Title: "Wyczyść pamięć DNS", Took: "chwilę", Tool: "ipconfig /flushdns",
			Note:    "Pomaga, gdy jedna strona nie działa, a na telefonie w tej samej sieci działa. Internetu nie przyspiesza.",
			program: tool("ipconfig.exe"), arguments: []string{"/flushdns"}, verdict: plain("Pamięć DNS jest pusta.", "Nie udało się. Szczegóły są niżej.")},
	}
}

var clean = regexp.MustCompile(`(?i)did not find any integrity violations|nie znalaz\S+ (żadnych )?narusze`)

// integrity mówi tylko o dobrym wyniku. sfc pisze w języku systemu, a jego kody nie są nigdzie opisane,
// więc przy każdym innym wyniku okno pokazuje po prostu to, co napisał.
func integrity(_ int, text string) string {
	if clean.MatchString(text) {
		return "Pliki Windowsa są całe."
	}
	return ""
}

func plain(good, bad string) func(int, string) string {
	return func(code int, _ string) string {
		if code == 0 {
			return good
		}
		return bad
	}
}
