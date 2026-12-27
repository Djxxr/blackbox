package diagnose

import "strings"

// stopCode opisuje stop code. Nazwy są oficjalne, więc można je wyszukać w sieci.
type stopCode struct {
	name    string
	meaning string
	suspect suspect
}

type suspect int

const (
	driver suspect = iota
	graphics
	memory
	disk
	hardware
	systemFiles
)

var stopCodes = map[string]stopCode{
	"0xa":   {"IRQL_NOT_LESS_OR_EQUAL", "Sterownik albo system sięgnął do pamięci w chwili, gdy nie było mu wolno.", driver},
	"0xd1":  {"DRIVER_IRQL_NOT_LESS_OR_EQUAL", "Sterownik sięgnął do pamięci w chwili, gdy nie było mu wolno.", driver},
	"0x1a":  {"MEMORY_MANAGEMENT", "System znalazł niespójne dane w zarządzaniu pamięcią.", memory},
	"0x19":  {"BAD_POOL_HEADER", "Któryś sterownik nadpisał obszar pamięci należący do systemu.", driver},
	"0xc2":  {"BAD_POOL_CALLER", "Sterownik nieprawidłowo poprosił o pamięć.", driver},
	"0x4e":  {"PFN_LIST_CORRUPT", "Lista stron pamięci okazała się uszkodzona.", memory},
	"0x50":  {"PAGE_FAULT_IN_NONPAGED_AREA", "System sięgnął do danych, których nie było w pamięci.", memory},
	"0x1e":  {"KMODE_EXCEPTION_NOT_HANDLED", "W jądrze systemu wystąpił błąd, którego nic nie przechwyciło.", driver},
	"0x7e":  {"SYSTEM_THREAD_EXCEPTION_NOT_HANDLED", "W jądrze systemu wystąpił błąd, którego nic nie przechwyciło.", driver},
	"0x3b":  {"SYSTEM_SERVICE_EXCEPTION", "Błąd wystąpił, gdy program poprosił system o wykonanie czynności.", driver},
	"0x139": {"KERNEL_SECURITY_CHECK_FAILURE", "System wykrył uszkodzone własne dane i zatrzymał się, żeby ich nie zapisać.", driver},
	"0x133": {"DPC_WATCHDOG_VIOLATION", "Któryś sterownik zajął CPU na zbyt długo.", driver},
	"0x101": {"CLOCK_WATCHDOG_TIMEOUT", "Jeden z rdzeni CPU przestał odpowiadać.", hardware},
	"0x124": {"WHEA_UNCORRECTABLE_ERROR", "Sprzęt zgłosił błąd, którego nie dało się naprawić.", hardware},
	"0x9f":  {"DRIVER_POWER_STATE_FAILURE", "Sterownik nie poradził sobie z usypianiem albo wybudzaniem.", driver},
	"0x116": {"VIDEO_TDR_FAILURE", "GPU przestał odpowiadać i nie dał się uruchomić ponownie.", graphics},
	"0x117": {"VIDEO_TDR_TIMEOUT_DETECTED", "GPU nie odpowiedział na czas.", graphics},
	"0x119": {"VIDEO_SCHEDULER_INTERNAL_ERROR", "Błąd w kolejce zadań GPU.", graphics},
	"0x7a":  {"KERNEL_DATA_INPAGE_ERROR", "Nie udało się odczytać z dysku danych potrzebnych systemowi.", disk},
	"0x24":  {"NTFS_FILE_SYSTEM", "Błąd wystąpił przy obsłudze plików na dysku.", disk},
	"0xef":  {"CRITICAL_PROCESS_DIED", "Zamknął się proces, bez którego Windows nie może działać.", systemFiles},
	"0xf7":  {"DRIVER_OVERRAN_STACK_BUFFER", "Sterownik zapisał dane poza przydzielonym miejscem.", driver},
}

// exceptions tłumaczy kody, z jakimi kończą się programy na Windowsie i Linuksie.
var exceptions = map[string]string{
	"0xc0000005": "program sięgnął do pamięci, do której nie miał prawa",
	"0xc0000006": "nie udało się odczytać z dysku części programu",
	"0xc000001d": "program trafił na polecenie, którego procesor nie zna",
	"0xc0000094": "program podzielił przez zero",
	"0xc00000fd": "program zużył całe miejsce na zagnieżdżone czynności",
	"0xc0000135": "zabrakło pliku potrzebnego do startu",
	"0xc0000142": "nie udało się przygotować biblioteki przy starcie",
	"0xc0000374": "program uszkodził własną pamięć",
	"0xc0000409": "program wykrył u siebie poważny błąd i sam się zatrzymał",
	"0x80000003": "program zatrzymał się na breakpoincie, czyli w miejscu do szukania błędów",
	"0xe0434352": "błąd programu napisanego w .NET",
	"SIGSEGV":    "program sięgnął do pamięci, do której nie miał prawa",
	"SIGABRT":    "program wykrył u siebie poważny błąd i sam się zatrzymał",
	"SIGILL":     "program trafił na polecenie, którego procesor nie zna",
	"SIGBUS":     "program sięgnął do danych, których nie dało się odczytać",
	"SIGFPE":     "program wykonał niedozwolone działanie, np. dzielenie przez zero",
	"SIGTRAP":    "program zatrzymał się na breakpoincie, czyli w miejscu do szukania błędów",
}

// Początki nazw plików, z których składają się sterowniki kart graficznych.
var graphicsModules = []string{
	"nvwgf", "nvoglv", "nvd3d", "nvlddmkm", "nvcuda", "nvgpucomp", "atidxx", "atikmd", "amdxx", "amdxc", "amdvlk", "atio6",
	"igd", "igxel", "igvk", "libnvidia", "radeonsi", "libvulkan",
}

// systemModules to pliki, w których kończy wiele zupełnie różnych błędów. Samo trafienie w nie nic nie mówi.
var systemModules = []string{"ntdll.dll", "kernelbase.dll", "kernel32.dll", "ucrtbase.dll", "unknown", "combase.dll"}

func graphicsModule(module string) bool {
	module = strings.ToLower(module)
	for _, prefix := range graphicsModules {
		if strings.HasPrefix(module, prefix) {
			return true
		}
	}
	return false
}
