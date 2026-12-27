package eventlog

import (
	"regexp"
	"slices"
	"strings"
)

// Katalog znanych wpisów. Zasada jest ta sama co w diagnose: tytuł i znaczenie mówią, co system zapisał,
// a nie czyja to wina. Nowy wpis wystarczy dopisać tutaj.

type numbered struct {
	source string // początek nazwy źródła, małymi literami
	ids    []int
	known
}

var numberedEntries = []numbered{
	// Zasilanie i start
	{"microsoft-windows-kernel-power", []int{41}, known{Watch, "Komputer nie zamknął się normalnie", "Windows wystartował i zauważył, że poprzednim razem nie został zamknięty. Powodem mógł być zanik prądu, przytrzymany przycisk albo Blue Screen.", "Zobacz Issues: tam jest zebrane, co działo się chwilę wcześniej."}},
	{"eventlog", []int{6008}, known{Watch, "Poprzednie zamknięcie było niespodziewane", "To drugi ślad tego samego nagłego wyłączenia. Data w treści to chwila, w której komputer przestał działać.", "Zobacz Issues: tam jest zebrane, co działo się chwilę wcześniej."}},
	{"microsoft-windows-kernel-processor-power", []int{37}, known{Watch, "BIOS ogranicza prędkość CPU", "Płyta główna kazała procesorowi zwolnić. W laptopie na baterii to normalne, a w stacjonarnym bywa skutkiem temperatury albo ustawień zasilania.", "Jeśli komputer jest wolny, sprawdź temperaturę CPU i plan zasilania."}},
	{"microsoft-windows-kernel-boot", []int{29}, known{Ignore, "Szybki start się nie udał", "Windows nie mógł użyć zapisanego stanu, więc wystartował od zera. Trwało to tylko trochę dłużej.", ""}},
	{"microsoft-windows-winlogon", []int{6005, 6006}, known{Watch, "Logowanie trwało za długo", "Windows długo czekał na jeden ze swoich elementów przy logowaniu.", "Zajrzyj do Optimize, Startup. Zwykle pomaga mniej programów startujących z systemem."}},

	// Blue Screen i dumpy
	{"microsoft-windows-wer-systemerrorreporting", []int{1001}, known{Act, "Komputer uruchomił się ponownie po Blue Screen", "Windows zapisał stop code i zwykle też memory dump.", "Zobacz Issues: Blackbox tłumaczy tam ten kod."}},
	{"bugcheck", []int{1001}, known{Act, "Komputer uruchomił się ponownie po Blue Screen", "Windows zapisał stop code i zwykle też memory dump.", "Zobacz Issues: Blackbox tłumaczy tam ten kod."}},
	{"microsoft-windows-wer-systemerrorreporting", []int{1019}, known{Act, "Windows wskazał sterownik powiązany z Blue Screen", "Nazwa sterownika jest w treści. To podejrzenie systemu, a nie wyrok: składniki Windowsa często tylko trafiają na złe dane.", "Zobacz Issues: Blackbox zestawia to z resztą śladów."}},
	{"volmgr", []int{162}, known{Ignore, "Memory dump zapisał się poprawnie", "Po Blue Screen został plik, z którego można odczytać sterownik.", ""}},
	{"volmgr", []int{161, 46}, known{Watch, "Nie udało się przygotować memory dumpa", "Przy następnym Blue Screen może zabraknąć pliku, który pomaga znaleźć sterownik.", "Sprawdź, czy na dysku systemowym jest miejsce i czy pagefile jest włączony."}},

	// Sprzęt
	{"microsoft-windows-whea-logger", []int{17}, known{Watch, "Skorygowany błąd na PCI Express", "Przy przesyłaniu danych zdarzył się błąd i sprzęt od razu go poprawił. Nic nie zginęło.", "Zajmij się tym, dopiero gdy wpisów są setki: zaktualizuj BIOS i sprawdź, czy karty są dobrze osadzone."}},
	{"microsoft-windows-whea-logger", []int{19, 47}, known{Watch, "Skorygowany błąd CPU albo RAM-u", "Sprzęt wykrył błąd i sam go poprawił. Pojedynczy wpis niczym nie grozi, a wiele oznacza niestabilność.", "Jeśli wraca, wyłącz overclocking, undervolting i profil XMP lub EXPO."}},
	{"microsoft-windows-whea-logger", []int{1, 18, 20, 46}, known{Act, "Poważny błąd sprzętu", "CPU, RAM albo płyta główna zgłosiły błąd, którego nie dało się naprawić.", "Przywróć w BIOS-ie ustawienia fabryczne CPU i RAM-u, potem zrób test RAM-u."}},
	{"display", []int{4101}, known{Watch, "Sterownik GPU przestał odpowiadać i wstał", "Ekran mógł na chwilę zgasnąć. Windows uruchomił sterownik od nowa.", "Jeśli wraca, zainstaluj aktualny sterownik GPU, a gdy zaczęło się po aktualizacji, wróć do poprzedniego."}},
	{"nvlddmkm", []int{13, 14, 153}, known{Watch, "Błąd zgłoszony przez sterownik NVIDIA", "Sterownik zapisał błąd GPU. Taki sam wpis powstaje przy błędzie gry, sterownika i samej karty.", "Jeśli gry się zamykają, zacznij od czystej instalacji sterownika i wyłącz overclocking GPU."}},
	{"bthusb", []int{17}, known{Watch, "Bluetooth przestał działać", "Windows stracił kontakt z modułem Bluetooth.", "Zwykle pomaga restart albo nowy sterownik Bluetooth."}},
	{"microsoft-windows-kernel-pnp", []int{219}, known{Ignore, "Sterownik nie wczytał się za pierwszym razem", "Zdarza się przy podłączaniu i wybudzaniu urządzeń. Windows zwykle próbuje jeszcze raz i to działa.", ""}},
	{"microsoft-windows-driverframeworks-usermode", []int{10110, 10111}, known{Watch, "Kłopot ze sterownikiem urządzenia", "Sterownik jednego z urządzeń, najczęściej na USB, przestał działać i Windows próbował go podnieść.", "Jeśli urządzenie gubi połączenie, podłącz je do innego portu i zaktualizuj jego sterownik."}},

	// Dyski
	{"disk", []int{7}, known{Act, "Bad sector na dysku", "Dysk nie zdołał odczytać albo zapisać fragmentu danych.", "Najpierw skopiuj ważne pliki, potem sprawdź SMART w Deep scan."}},
	{"disk", []int{52}, known{Act, "Dysk sam zapowiada awarię", "SMART przewiduje, że dysk niedługo padnie.", "Od razu skopiuj ważne pliki i zaplanuj wymianę dysku."}},
	{"disk", []int{11}, known{Act, "Błąd kontrolera dysku", "Windows miał kłopot z połączeniem z dyskiem. Winny bywa kabel, obudowa USB albo sam dysk.", "Skopiuj ważne pliki, sprawdź kabel i SMART."}},
	{"disk", []int{51}, known{Watch, "Błąd dysku przy pamięci wirtualnej", "Zapis albo odczyt pagefile się nie udał. Przy dyskach USB zdarza się po wyjęciu bez odłączenia.", "Jeśli to dysk wbudowany, sprawdź SMART w Deep scan."}},
	{"disk", []int{153}, known{Watch, "Dysk odpowiadał za wolno", "Windows musiał powtórzyć zapis albo odczyt. Komputer mógł w tym czasie stanąć.", "Jeśli wraca, sprawdź SMART i połączenie dysku."}},
	{"disk", []int{157}, known{Watch, "Dysk zniknął bez uprzedzenia", "Zwykle to wyjęty pendrive albo dysk USB. Dysk wbudowany nie powinien znikać.", "Jeśli to dysk wbudowany, sprawdź jego kabel albo osadzenie w M.2."}},
	{"disk", []int{158}, known{Ignore, "Dwa dyski mają ten sam identyfikator", "Tak bywa po sklonowaniu dysku i przy dyskach wirtualnych.", ""}},
	{"stor", []int{129}, known{Watch, "Dysk nie odpowiedział i został zresetowany", "Windows długo czekał na dysk, po czym połączył się z nim od nowa. Komputer mógł na kilka sekund stanąć.", "Jeśli wraca, zaktualizuj firmware SSD i sterownik kontrolera, sprawdź SMART."}},
	{"iastor", []int{129}, known{Watch, "Dysk nie odpowiedział i został zresetowany", "Windows długo czekał na dysk, po czym połączył się z nim od nowa. Komputer mógł na kilka sekund stanąć.", "Jeśli wraca, zaktualizuj firmware SSD i sterownik Intel RST, sprawdź SMART."}},
	{"storahci", []int{11}, known{Act, "Błąd kontrolera dysku", "Połączenie z dyskiem zgłosiło błąd.", "Skopiuj ważne pliki, sprawdź kabel SATA i SMART."}},
	{"stornvme", []int{11}, known{Act, "Błąd kontrolera dysku NVMe", "Połączenie z dyskiem zgłosiło błąd.", "Skopiuj ważne pliki, sprawdź osadzenie dysku i SMART."}},
	{"ntfs", []int{55}, known{Act, "Uszkodzony system plików", "Część informacji o plikach na dysku jest niespójna.", "Skopiuj ważne pliki, a potem sprawdź dysk narzędziem Windowsa."}},
	{"microsoft-windows-ntfs", []int{55}, known{Act, "Uszkodzony system plików", "Część informacji o plikach na dysku jest niespójna.", "Skopiuj ważne pliki, a potem sprawdź dysk narzędziem Windowsa."}},
	{"ntfs", []int{50, 137, 140}, known{Watch, "Nie wszystko udało się zapisać na dysk", "Dane czekające na zapis nie trafiły na dysk. Najczęściej dotyczy wyjętych pendrive'ów i dysków USB.", "Odłączaj dyski USB przez „Bezpieczne usuwanie sprzętu”. Jeśli to dysk wbudowany, sprawdź SMART."}},
	{"microsoft-windows-ntfs", []int{50, 137, 140}, known{Watch, "Nie wszystko udało się zapisać na dysk", "Dane czekające na zapis nie trafiły na dysk. Najczęściej dotyczy wyjętych pendrive'ów i dysków USB.", "Odłączaj dyski USB przez „Bezpieczne usuwanie sprzętu”. Jeśli to dysk wbudowany, sprawdź SMART."}},

	// Pamięć i programy
	{"microsoft-windows-resource-exhaustion-detector", []int{2004}, known{Act, "Zaczęło brakować RAM-u", "Windows zapisał też, które programy zajmowały go najwięcej. Są w treści wpisu.", "Zamknij te programy, a jeśli to norma, pomyśl o większym RAM-ie."}},
	{"application error", []int{1000}, known{Watch, "Crash programu", "Program zamknął się przez błąd. W treści jest jego nazwa i moduł, w którym błąd wystąpił.", "Jeśli zamyka się często, zobacz Issues."}},
	{"application hang", []int{1002}, known{Watch, "Program przestał odpowiadać", "Windows zamknął program, który nie reagował.", "Jeśli to się powtarza, zobacz Issues."}},
	{".net runtime", []int{1023, 1026}, known{Watch, "Crash programu napisanego w .NET", "Program zamknął się przez błąd, którego nie obsłużył. To szczegóły tego samego crashu, który zwykle zapisuje też Application Error.", "Zaktualizuj program, którego nazwa jest w treści."}},
	{"sidebyside", []int{33, 35, 59, 63, 72, 78, 80}, known{Ignore, "Program ma błąd w opisie swoich bibliotek", "Jeden z programów prosi o bibliotekę, której nie ma, albo ma źle zapisany plik manifest.", "Jeśli któryś program się nie uruchamia, zainstaluj pakiety Microsoft Visual C++."}},
	{"microsoft-windows-restartmanager", []int{10006, 10010}, known{Ignore, "Instalator nie mógł zamknąć programu", "Podczas instalacji lub aktualizacji jakiś program był w użyciu.", ""}},

	// Usługi
	{"service control manager", []int{7000, 7001, 7009, 7022, 7024, 7038}, known{Watch, "Usługa nie wystartowała", "Jeden z programów działających w tle nie uruchomił się razem z systemem. Jego nazwa jest w treści.", "Jeśli program, do którego należy, działa, nic nie rób. Jeśli nie, zainstaluj go ponownie."}},
	{"service control manager", []int{7011}, known{Watch, "Usługa długo nie odpowiadała", "Windows czekał na nią ponad 30 sekund. Często dzieje się tak, gdy cały komputer jest przeciążony.", "Jeśli w tej chwili komputer mulił, zobacz Optimize, Slowdown."}},
	{"service control manager", []int{7023, 7031, 7034}, known{Watch, "Usługa niespodziewanie się zamknęła", "Program działający w tle zakończył się przez błąd. Windows zwykle uruchamia go ponownie.", "Reaguj, gdy ta sama usługa powtarza się co chwilę."}},
	{"service control manager", []int{7026}, known{Ignore, "Sterownik startowy się nie wczytał", "Często dotyczy sterownika sprzętu, którego nie ma w tym komputerze.", ""}},
	{"service control manager", []int{7030, 7043}, known{Ignore, "Drobna uwaga do działania usługi", "Usługa ma nietypowe ustawienia albo zamykała się dłużej niż zwykle.", ""}},
	{"microsoft-windows-distributedcom", []int{10016}, known{Ignore, "Brak uprawnienia, którego Windows nie potrzebuje", "Najsłynniejszy fałszywy alarm w Event Logu. Microsoft sam radzi go ignorować.", ""}},
	{"microsoft-windows-distributedcom", []int{10005, 10010}, known{Ignore, "Składnik Windowsa nie zgłosił się na czas", "Zdarza się przy starcie, zamykaniu i aktualizacjach. Zwykle nie ma żadnego skutku.", ""}},
	{"dcom", []int{10016, 10005, 10010}, known{Ignore, "Składnik Windowsa nie zgłosił się na czas", "Zdarza się przy starcie, zamykaniu i aktualizacjach. Zwykle nie ma żadnego skutku.", ""}},

	// Sieć i zegar
	{"microsoft-windows-dns-client", []int{1014}, known{Watch, "Nie udało się znaleźć adresu strony", "Serwer DNS nie odpowiedział na czas. Pojedyncze wpisy to chwilowy brak internetu.", "Jeśli strony często się nie otwierają, zmień serwer DNS albo uruchom ponownie router."}},
	{"tcpip", []int{4199}, known{Act, "Dwa urządzenia mają ten sam adres IP", "Inne urządzenie w sieci używa adresu tego komputera, więc połączenie może się rwać.", "Włącz automatyczny adres IP albo uruchom ponownie router."}},
	{"tcpip", []int{4231, 4266}, known{Watch, "Skończyły się wolne porty sieciowe", "Programy otworzyły naraz tak dużo połączeń, że dla nowych zabrakło miejsca. Internet mógł wtedy nie działać, choć kabel i router były sprawne.", "Jeśli wraca, zamykaj po kolei programy, które otwierają wiele połączeń, np. torrenty, serwery i boty."}},
	{"tcpip", []int{4207}, known{Watch, "Jedna z kart sieciowych nie wystartowała", "Często to karta wirtualna, np. od VPN albo maszyny wirtualnej.", "Jeśli internet działa, nic nie rób."}},
	{"microsoft-windows-dhcp-client", []int{1001, 1002, 1003}, known{Watch, "Router nie przydzielił adresu IP", "Komputer nie dostał odpowiedzi od routera.", "Jeśli internet nie działa, uruchom ponownie router."}},
	{"microsoft-windows-time-service", []int{36, 47, 129, 134}, known{Ignore, "Nie udało się ustawić zegara z internetu", "Serwer czasu nie odpowiedział. Windows spróbuje ponownie.", ""}},
	{"schannel", []int{36871, 36874, 36887, 36888}, known{Ignore, "Nieudane szyfrowane połączenie", "Jakiś program i serwer nie dogadały się co do szyfrowania. Zwykle bez skutku.", ""}},
	{"e1", []int{27}, known{Watch, "Odłączony kabel sieciowy", "Karta sieciowa Intel straciła połączenie. Tak samo wygląda restart routera.", "Jeśli internet się rwie, sprawdź kabel."}},
	{"e2", []int{27}, known{Watch, "Odłączony kabel sieciowy", "Karta sieciowa Intel straciła połączenie. Tak samo wygląda restart routera.", "Jeśli internet się rwie, sprawdź kabel."}},

	// Aktualizacje i bezpieczeństwo systemu
	{"microsoft-windows-windowsupdateclient", []int{20}, known{Watch, "Nieudana aktualizacja", "Windows próbował coś zainstalować i mu się nie udało. Zwykle sam próbuje ponownie.", "Jeśli wraca, uruchom komputer ponownie i sprawdź Windows Update."}},
	{"microsoft-windows-tpm-wmi", []int{1795, 1796, 1801}, known{Watch, "Certyfikaty Secure Boot czekają na wymianę", "Stare certyfikaty Microsoftu wygasły w 2026 roku, a ten komputer nie ma jeszcze wszystkich nowych. Działa dalej, ale nie dostanie części zabezpieczeń startu.", "Instaluj aktualizacje Windowsa i sprawdź, czy producent płyty wydał nowy BIOS."}},
	{"microsoft-windows-security-spp", []int{8198, 1014, 8200}, known{Watch, "Nie udało się sprawdzić licencji Windowsa", "Windows nie połączył się z serwerem aktywacji.", "Sprawdź w Ustawieniach, w Aktywacji, czy Windows jest aktywny."}},
	{"microsoft-windows-windows firewall with advanced security", []int{2042}, known{Ignore, "Zapora zgłosiła błąd odczytu konfiguracji", "Znana pomyłka Windowsa 11. Microsoft potwierdził, że zapora działa normalnie, a wpis można ignorować.", ""}},
	{"microsoft-windows-certificateservicesclient-certenroll", []int{86, 82}, known{Ignore, "Nie udało się pobrać certyfikatu TPM", "Windows próbuje pobrać certyfikat, którego domowy komputer nie potrzebuje.", ""}},

	// Znany szum
	{"microsoft-windows-user profiles service", []int{1530, 1534}, known{Ignore, "Program trzymał ustawienia przy wylogowaniu", "Windows sam to posprzątał.", ""}},
	{"microsoft-windows-user profiles service", []int{1511, 1515}, known{Act, "Windows użył tymczasowego profilu", "Zwykły profil się nie wczytał, więc zmiany z takiej sesji znikną po wylogowaniu.", "Nie zapisuj nic ważnego na pulpicie i uruchom komputer ponownie. Jeśli to wraca, profil jest uszkodzony."}},
	{"microsoft-windows-wmi", []int{10, 5605, 5612}, known{Ignore, "Uwaga od WMI", "Wewnętrzny mechanizm Windowsa odrzucił jakieś zapytanie. Bez skutku dla użytkownika.", ""}},
	{"microsoft-windows-perflib", nil, known{Ignore, "Licznik wydajności się nie wczytał", "Jeden z programów dodał licznik, którego Windows nie umie odczytać.", ""}},
	{"perflib", nil, known{Ignore, "Licznik wydajności się nie wczytał", "Jeden z programów dodał licznik, którego Windows nie umie odczytać.", ""}},
	{"esent", []int{454, 455, 489, 490}, known{Ignore, "Baza danych Windowsa była zajęta", "Składnik systemu nie mógł otworzyć swojego pliku. Zwykle udaje się to za chwilę.", ""}},
	{"vss", []int{13, 8193, 8194, 12289, 12292}, known{Watch, "Kłopot z kopią w tle", "Tego mechanizmu używają punkty przywracania i programy do backupu.", "Jeśli robisz backupy, sprawdź, czy ostatni się udał."}},
}

type phrased struct {
	pattern *regexp.Regexp
	known
}

var phrasedEntries = []phrased{
	{regexp.MustCompile(`Out of memory: Killed process|oom-kill`), known{Act, "Zabrakło RAM-u", "System zamknął program, żeby uratować resztę. Jego nazwa jest w treści.", "Zamknij programy, których nie używasz, albo włącz swap lub zram."}},
	{regexp.MustCompile(`temperature.*throttled|clock throttled`), known{Watch, "CPU zwolnił przez temperaturę", "Procesor się nagrzał i sam ograniczył prędkość.", "Sprawdź kurz, wentylatory i pastę termoprzewodzącą."}},
	{regexp.MustCompile(`I/O error, dev`), known{Act, "Błąd odczytu albo zapisu na dysku", "Dysk nie wykonał polecenia. Przy pendrivie wystarczy, że ktoś go wyjął.", "Jeśli to dysk wbudowany, skopiuj ważne pliki i sprawdź SMART."}},
	{regexp.MustCompile(`(?i)(EXT4-fs|BTRFS|XFS).*(error|corrupt)`), known{Act, "Błąd systemu plików", "Informacje o plikach na partycji są niespójne.", "Skopiuj ważne pliki, a potem sprawdź partycję z pendrive'a live."}},
	{regexp.MustCompile(`nvme.*(timeout|resetting controller)`), known{Watch, "Dysk NVMe nie odpowiedział na czas", "System połączył się z nim od nowa. Komputer mógł na chwilę stanąć.", "Jeśli wraca, zaktualizuj firmware SSD i sprawdź SMART."}},
	{regexp.MustCompile(`ata\d+.*(failed command|link is slow|hard resetting link)`), known{Watch, "Kłopot z dyskiem SATA", "Dysk albo kabel nie odpowiadał jak trzeba.", "Sprawdź kabel SATA i SMART."}},
	{regexp.MustCompile(`mce: .*Hardware Error`), known{Act, "Błąd sprzętu (MCE)", "CPU, RAM albo płyta główna zgłosiły błąd.", "Przywróć w BIOS-ie ustawienia fabryczne CPU i RAM-u, potem zrób test RAM-u."}},
	{regexp.MustCompile(`PCIe Bus Error: severity=Correct`), known{Watch, "Skorygowany błąd na PCI Express", "Sprzęt od razu poprawił błąd przesyłania. Nic nie zginęło.", "Zajmij się tym, dopiero gdy wpisów są setki."}},
	{regexp.MustCompile(`NVRM: Xid`), known{Watch, "Błąd zgłoszony przez sterownik NVIDIA", "Taki sam wpis powstaje przy błędzie gry, sterownika i samej karty.", "Jeśli gry się zamykają, zaktualizuj sterownik i wyłącz overclocking GPU."}},
	{regexp.MustCompile(`amdgpu.*(timeout|GPU reset)|i915.*GPU HANG`), known{Watch, "GPU przestał odpowiadać i wstał", "Ekran mógł na chwilę zgasnąć.", "Zaktualizuj system. Jeśli zaczęło się po aktualizacji, wybierz poprzedni kernel."}},
	{regexp.MustCompile(`soft lockup|hung_task|blocked for more than \d+ seconds`), known{Act, "Część systemu stanęła na dłużej", "Kernel zauważył, że coś nie ruszyło się przez wiele sekund.", "Zobacz na Timeline, co wtedy pracowało. Częsty powód to dysk albo sterownik."}},
	{regexp.MustCompile(`usb.*(device descriptor read|not accepting address|unable to enumerate)`), known{Watch, "Urządzenie USB nie działa poprawnie", "System nie dogadał się z urządzeniem na USB.", "Podłącz je do innego portu albo innym kablem."}},
	{regexp.MustCompile(`segfault at|dumped core`), known{Watch, "Crash programu", "Program zamknął się przez błąd. Jego nazwa jest w treści.", "Jeśli zamyka się często, zobacz Issues."}},
	{regexp.MustCompile(`Failed to start |Failed with result`), known{Watch, "Usługa nie działa", "Program działający w tle nie wystartował albo zakończył się błędem.", "Szczegóły pokaże „systemctl status” z nazwą usługi z treści."}},
	{regexp.MustCompile(`irect firmware load.*failed|failed to load firmware|firmware.*not found`), known{Watch, "Brakuje firmware'u dla urządzenia", "Sterownik szuka pliku, którego nie ma. Często ma w zapasie starszą wersję i działa dalej.", "Jeśli Wi-Fi albo Bluetooth nie działa, zainstaluj pakiet linux-firmware."}},
	{regexp.MustCompile(`authentication failure|FAILED SU`), known{Watch, "Nieudane logowanie", "Ktoś podał złe hasło. Najczęściej to zwykła pomyłka przy sudo.", "Zwróć uwagę, jeśli to nie byłeś Ty."}},
	{regexp.MustCompile(`ACPI (BIOS )?(Error|Warning|Exception)`), known{Ignore, "Drobny błąd w BIOS-ie", "Producent płyty popełnił błąd w tabelach ACPI. Prawie każdy komputer ma takie wpisy.", ""}},
	{regexp.MustCompile(`SGX disabled|interrupt took too long|watchdog did not stop|No irq handler for vector|supply .* not found, using dummy`), known{Ignore, "Techniczna uwaga kernela", "Informacja dla programistów, bez skutku dla użytkownika.", ""}},
}

func explain(entry Entry) (known, bool) {
	if entry.ID != 0 {
		source := strings.ToLower(entry.Source)
		for _, candidate := range numberedEntries {
			if matches(source, candidate.source) && (candidate.ids == nil || slices.Contains(candidate.ids, entry.ID)) {
				return candidate.known, true
			}
		}
		return known{}, false
	}
	for _, candidate := range phrasedEntries {
		if candidate.pattern.MatchString(entry.Message) {
			return candidate.known, true
		}
	}
	return known{}, false
}

// Sterowniki dysków i kart sieciowych mają rodziny nazw: storahci, stornvme, iaStorAC, e1rexpress.
var families = []string{"stor", "iastor", "e1", "e2"}

func matches(source, wanted string) bool {
	return source == wanted || slices.Contains(families, wanted) && strings.HasPrefix(source, wanted)
}
