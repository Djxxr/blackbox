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

// Full paths to system32 are necessary: the process has administrator rights,
// so it can't look for tools in folders a standard account writes to.
func jobs() []Job {
	system := directory(getSystemDirectory)
	drive := filepath.VolumeName(directory(getWindowsDirectory))
	tool := func(name string) string { return filepath.Join(system, name) }
	return []Job{
		{ID: "disk", Kind: Check, Title: "Check the file system", Took: "from a minute to a quarter of an hour", Tool: "chkdsk " + drive + " /scan",
			Note:    "Looks for errors on disk " + drive + " without a restart. It fixes small ones right away and tells you when larger ones need a restart.",
			program: tool("chkdsk.exe"), arguments: []string{drive, "/scan"},
			verdict: func(code int, _ string) string {
				switch code {
				case 0:
					return "The file system is fine."
				case 1:
					return "There were errors and they have been fixed."
				}
				return "chkdsk found something it can't fix without a restart. Details are below."
			}},
		{ID: "files", Kind: Check, Title: "Check Windows files", Took: "3 to 15 minutes", Tool: "sfc /verifyonly",
			Note:    "Compares system files with the originals. It changes nothing. A good first step after a Blue Screen.",
			program: tool("sfc.exe"), arguments: []string{"/verifyonly"}, verdict: integrity},
		{ID: "image", Kind: Check, Title: "Check the Windows component store", Took: "2 to 10 minutes", Tool: "DISM /ScanHealth",
			Note:    "sfc takes healthy files for repairs from this store. It changes nothing.",
			program: tool("Dism.exe"), arguments: []string{"/Online", "/English", "/Cleanup-Image", "/ScanHealth"},
			verdict: func(_ int, text string) string {
				switch {
				case strings.Contains(text, "No component store corruption detected"):
					return "The store is intact."
				case strings.Contains(text, "component store is repairable"):
					return "The store is damaged but can be repaired. Use the repair below."
				}
				return ""
			}},
		{ID: "image-repair", Kind: Repair, Title: "Repair the Windows component store", Took: "5 to 30 minutes", Tool: "DISM /RestoreHealth",
			Note:    "Downloads missing files from Windows Update. Do this before sfc if the check found something.",
			program: tool("Dism.exe"), arguments: []string{"/Online", "/English", "/Cleanup-Image", "/RestoreHealth"},
			verdict: func(code int, text string) string {
				if code == 0 && strings.Contains(text, "completed successfully") {
					return "The store is intact."
				}
				return "The repair failed. Details are below."
			}},
		{ID: "files-repair", Kind: Repair, Title: "Repair Windows files", Took: "5 to 20 minutes", Tool: "sfc /scannow",
			Note:    "Replaces damaged system files with the originals. It doesn't touch your files.",
			program: tool("sfc.exe"), arguments: []string{"/scannow"}, verdict: integrity},
		{ID: "trim", Kind: Tidy, Title: "Optimize the system disk", Took: "usually under a minute on an SSD", Tool: "defrag " + drive + " /O",
			Note:    "Runs TRIM on an SSD and defragmentation on an HDD. Windows usually does this by itself once a week.",
			program: tool("defrag.exe"), arguments: []string{drive, "/O"}, verdict: plain("Done.", "Windows didn't finish the optimization. Details are below.")},
		{ID: "components", Kind: Tidy, Title: "Remove old update versions", Took: "a few to 30 minutes", Tool: "DISM /StartComponentCleanup",
			Note:    "Shrinks the WinSxS folder in a safe way. It usually frees a few hundred MB to a few GB. Older updates can't be uninstalled afterwards.",
			program: tool("Dism.exe"), arguments: []string{"/Online", "/English", "/Cleanup-Image", "/StartComponentCleanup"}, verdict: plain("Done.", "The cleanup failed. Details are below.")},
		{ID: "dns", Kind: Tidy, Title: "Clear the DNS cache", Took: "a moment", Tool: "ipconfig /flushdns",
			Note:    "Helps when one website doesn't work here but works on a phone on the same network. It doesn't speed up the internet.",
			program: tool("ipconfig.exe"), arguments: []string{"/flushdns"}, verdict: plain("The DNS cache is empty.", "It failed. Details are below.")},
	}
}

var clean = regexp.MustCompile(`(?i)did not find any integrity violations|nie znalaz\S+ (żadnych )?narusze`)

// integrity speaks only of a good result. sfc writes in the language of the system, and its codes aren't described anywhere,
// so with any other result the window simply shows what it wrote.
func integrity(_ int, text string) string {
	if clean.MatchString(text) {
		return "Windows files are intact."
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
