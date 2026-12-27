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
	"0xa":   {"IRQL_NOT_LESS_OR_EQUAL", "A driver or the system accessed memory at a moment when it wasn't allowed to.", driver},
	"0xd1":  {"DRIVER_IRQL_NOT_LESS_OR_EQUAL", "A driver accessed memory at a moment when it wasn't allowed to.", driver},
	"0x1a":  {"MEMORY_MANAGEMENT", "The system found inconsistent data in memory management.", memory},
	"0x19":  {"BAD_POOL_HEADER", "A driver overwrote memory that belongs to the system.", driver},
	"0xc2":  {"BAD_POOL_CALLER", "A driver made an invalid memory request.", driver},
	"0x4e":  {"PFN_LIST_CORRUPT", "The list of memory pages turned out to be damaged.", memory},
	"0x50":  {"PAGE_FAULT_IN_NONPAGED_AREA", "The system reached for data that wasn't in memory.", memory},
	"0x1e":  {"KMODE_EXCEPTION_NOT_HANDLED", "An error in the system kernel wasn't caught by anything.", driver},
	"0x7e":  {"SYSTEM_THREAD_EXCEPTION_NOT_HANDLED", "An error in the system kernel wasn't caught by anything.", driver},
	"0x3b":  {"SYSTEM_SERVICE_EXCEPTION", "The error occurred when a program asked the system to do something.", driver},
	"0x139": {"KERNEL_SECURITY_CHECK_FAILURE", "The system found its own data damaged and stopped so it wouldn't be saved.", driver},
	"0x133": {"DPC_WATCHDOG_VIOLATION", "A driver occupied the CPU for too long.", driver},
	"0x101": {"CLOCK_WATCHDOG_TIMEOUT", "One of the CPU cores stopped responding.", hardware},
	"0x124": {"WHEA_UNCORRECTABLE_ERROR", "The hardware reported an error that couldn't be corrected.", hardware},
	"0x9f":  {"DRIVER_POWER_STATE_FAILURE", "A driver couldn't handle going to sleep or waking up.", driver},
	"0x116": {"VIDEO_TDR_FAILURE", "The GPU stopped responding and couldn't be restarted.", graphics},
	"0x117": {"VIDEO_TDR_TIMEOUT_DETECTED", "The GPU didn't respond in time.", graphics},
	"0x119": {"VIDEO_SCHEDULER_INTERNAL_ERROR", "An error in the GPU's work queue.", graphics},
	"0x7a":  {"KERNEL_DATA_INPAGE_ERROR", "Data needed by the system couldn't be read from the disk.", disk},
	"0x24":  {"NTFS_FILE_SYSTEM", "The error occurred while handling files on the disk.", disk},
	"0xef":  {"CRITICAL_PROCESS_DIED", "A process Windows can't run without has closed.", systemFiles},
	"0xf7":  {"DRIVER_OVERRAN_STACK_BUFFER", "A driver wrote data outside the space it was given.", driver},
}

// exceptions tłumaczy kody, z jakimi kończą się programy na Windowsie i Linuksie.
var exceptions = map[string]string{
	"0xc0000005": "the program accessed memory it had no right to",
	"0xc0000006": "part of the program couldn't be read from the disk",
	"0xc000001d": "the program hit an instruction the processor doesn't know",
	"0xc0000094": "the program divided by zero",
	"0xc00000fd": "the program used up all its stack space",
	"0xc0000135": "a file needed to start was missing",
	"0xc0000142": "a library couldn't be prepared at startup",
	"0xc0000374": "the program damaged its own memory",
	"0xc0000409": "the program detected a serious error in itself and stopped",
	"0x80000003": "the program stopped at a breakpoint, a spot used for finding bugs",
	"0xe0434352": "an error in a program written in .NET",
	"SIGSEGV":    "the program accessed memory it had no right to",
	"SIGABRT":    "the program detected a serious error in itself and stopped",
	"SIGILL":     "the program hit an instruction the processor doesn't know",
	"SIGBUS":     "the program reached for data that couldn't be read",
	"SIGFPE":     "the program did something illegal, such as dividing by zero",
	"SIGTRAP":    "the program stopped at a breakpoint, a spot used for finding bugs",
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
