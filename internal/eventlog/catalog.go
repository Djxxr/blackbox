package eventlog

import (
	"regexp"
	"slices"
	"strings"
)

// The catalog of known entries. The rule is the same as in diagnose: the title and meaning say what the system recorded,
// not whose fault it is. To add an entry, it is enough to write it here.

type numbered struct {
	source string // beginning of the source name, in lower case
	ids    []int
	known
}

var numberedEntries = []numbered{
	// Power and boot
	{"microsoft-windows-kernel-power", []int{41}, known{Watch, "The computer didn't shut down normally", "Windows started and noticed that it hadn't been shut down last time. The reason may be a power cut, a held power button or a Blue Screen.", "See Issues: it gathers what was happening a moment earlier."}},
	{"eventlog", []int{6008}, known{Watch, "The previous shutdown was unexpected", "A second trace of the same sudden power-off. The date in the text is the moment the computer stopped working.", "See Issues: it gathers what was happening a moment earlier."}},
	{"microsoft-windows-kernel-processor-power", []int{37}, known{Watch, "The BIOS is limiting CPU speed", "The motherboard told the processor to slow down. That's normal for a laptop on battery, while on a desktop it can come from temperature or power settings.", "If the computer is slow, check the CPU temperature and the power plan."}},
	{"microsoft-windows-kernel-boot", []int{29}, known{Ignore, "Fast startup failed", "Windows couldn't use the saved state, so it started from scratch. It only took a little longer.", ""}},
	{"microsoft-windows-winlogon", []int{6005, 6006}, known{Watch, "Signing in took too long", "Windows waited a long time for one of its components while signing in.", "Go to Optimize, Startup. Fewer programs starting with the system usually helps."}},

	// Blue Screen i dumpy
	{"microsoft-windows-wer-systemerrorreporting", []int{1001}, known{Act, "The computer restarted after a Blue Screen", "Windows saved the stop code and usually a memory dump too.", "See Issues: Blackbox explains the code there."}},
	{"bugcheck", []int{1001}, known{Act, "The computer restarted after a Blue Screen", "Windows saved the stop code and usually a memory dump too.", "See Issues: Blackbox explains the code there."}},
	{"microsoft-windows-wer-systemerrorreporting", []int{1019}, known{Act, "Windows named a driver related to the Blue Screen", "The driver's name is in the text. It's the system's suspicion, not a verdict: Windows components often just run into bad data.", "See Issues: Blackbox puts it together with the other traces."}},
	{"volmgr", []int{162}, known{Ignore, "The memory dump was saved correctly", "The Blue Screen left a file that can reveal the driver.", ""}},
	{"volmgr", []int{161, 46}, known{Watch, "A memory dump couldn't be prepared", "The next Blue Screen may leave no file to help find the driver.", "Check that the system disk has free space and that the pagefile is on."}},

	// Hardware
	{"microsoft-windows-whea-logger", []int{17}, known{Watch, "Corrected PCI Express error", "An error occurred while transferring data, and the hardware corrected it at once. Nothing was lost.", "Look into it only when there are hundreds of entries: update the BIOS and check that the cards are seated properly."}},
	{"microsoft-windows-whea-logger", []int{19, 47}, known{Watch, "Corrected CPU or RAM error", "The hardware found an error and corrected it. A single entry is harmless, while many mean instability.", "If it comes back, turn off overclocking, undervolting and the XMP or EXPO profile."}},
	{"microsoft-windows-whea-logger", []int{1, 18, 20, 46}, known{Act, "Serious hardware error", "The CPU, RAM or motherboard reported an error that couldn't be corrected.", "Restore factory CPU and RAM settings in the BIOS, then run a RAM test."}},
	{"display", []int{4101}, known{Watch, "The GPU driver stopped responding and recovered", "The screen may have gone dark for a moment. Windows restarted the driver.", "If it comes back, install the current GPU driver, or go back to the previous one if it started after an update."}},
	{"nvlddmkm", []int{13, 14, 153}, known{Watch, "Error reported by the NVIDIA driver", "The driver recorded a GPU error. A game bug, a driver bug and a fault in the card itself all leave the same entry.", "If games keep closing, start with a clean driver install and turn off GPU overclocking."}},
	{"bthusb", []int{17}, known{Watch, "Bluetooth stopped working", "Windows lost contact with the Bluetooth module.", "A restart or a new Bluetooth driver usually helps."}},
	{"microsoft-windows-kernel-pnp", []int{219}, known{Ignore, "A driver didn't load the first time", "This happens when devices are connected or wake up. Windows usually tries again and it works.", ""}},
	{"microsoft-windows-driverframeworks-usermode", []int{10110, 10111}, known{Watch, "Trouble with a device driver", "The driver of one device, most often on USB, stopped working and Windows tried to bring it back.", "If a device keeps losing its connection, plug it into another port and update its driver."}},

	// Disks
	{"disk", []int{7}, known{Act, "Bad sector on the disk", "The disk couldn't read or write a piece of data.", "First copy important files, then check SMART in Deep scan."}},
	{"disk", []int{52}, known{Act, "The disk itself predicts a failure", "SMART predicts that the disk will fail soon.", "Copy important files right away and plan to replace the disk."}},
	{"disk", []int{11}, known{Act, "Disk controller error", "Windows had trouble with the connection to the disk. The cable, a USB enclosure or the disk itself may be to blame.", "Copy important files, check the cable and SMART."}},
	{"disk", []int{51}, known{Watch, "Disk error in virtual memory", "A write to or read from the pagefile failed. With USB disks it happens after they are pulled out without ejecting.", "If it's an internal disk, check SMART in Deep scan."}},
	{"disk", []int{153}, known{Watch, "The disk responded too slowly", "Windows had to repeat a write or a read. The computer may have frozen at that moment.", "If it comes back, check SMART and the disk's connection."}},
	{"disk", []int{157}, known{Watch, "A disk disappeared without warning", "Usually a USB stick or USB disk that was pulled out. An internal disk shouldn't disappear.", "If it's an internal disk, check its cable or how it sits in the M.2 slot."}},
	{"disk", []int{158}, known{Ignore, "Two disks have the same identifier", "This happens after cloning a disk and with virtual disks.", ""}},
	{"stor", []int{129}, known{Watch, "The disk didn't respond and was reset", "Windows waited a long time for the disk, then reconnected to it. The computer may have frozen for a few seconds.", "If it comes back, update the SSD firmware and the controller driver, and check SMART."}},
	{"iastor", []int{129}, known{Watch, "The disk didn't respond and was reset", "Windows waited a long time for the disk, then reconnected to it. The computer may have frozen for a few seconds.", "If it comes back, update the SSD firmware and the Intel RST driver, and check SMART."}},
	{"storahci", []int{11}, known{Act, "Disk controller error", "The connection to the disk reported an error.", "Copy important files, check the SATA cable and SMART."}},
	{"stornvme", []int{11}, known{Act, "NVMe disk controller error", "The connection to the disk reported an error.", "Copy important files, check how the disk is seated and SMART."}},
	{"ntfs", []int{55}, known{Act, "Damaged file system", "Some of the information about files on the disk is inconsistent.", "Copy important files, then check the disk with the Windows tool."}},
	{"microsoft-windows-ntfs", []int{55}, known{Act, "Damaged file system", "Some of the information about files on the disk is inconsistent.", "Copy important files, then check the disk with the Windows tool."}},
	{"ntfs", []int{50, 137, 140}, known{Watch, "Not everything could be saved to the disk", "Data waiting to be written didn't reach the disk. It mostly concerns USB sticks and USB disks that were pulled out.", "Unplug USB disks through “Safely Remove Hardware”. If it's an internal disk, check SMART."}},
	{"microsoft-windows-ntfs", []int{50, 137, 140}, known{Watch, "Not everything could be saved to the disk", "Data waiting to be written didn't reach the disk. It mostly concerns USB sticks and USB disks that were pulled out.", "Unplug USB disks through “Safely Remove Hardware”. If it's an internal disk, check SMART."}},

	// Memory and programs
	{"microsoft-windows-resource-exhaustion-detector", []int{2004}, known{Act, "RAM started to run out", "Windows also recorded which programs took the most. They are in the entry's text.", "Close those programs, and if this is the norm, think about more RAM."}},
	{"application error", []int{1000}, known{Watch, "Program crash", "The program closed because of an error. The text has its name and the module where the error occurred.", "If it closes often, see Issues."}},
	{"application hang", []int{1002}, known{Watch, "A program stopped responding", "Windows closed a program that wasn't responding.", "If it keeps happening, see Issues."}},
	{".net runtime", []int{1023, 1026}, known{Watch, "Crash of a program written in .NET", "The program closed because of an error it didn't handle. These are details of the same crash that Application Error usually records too.", "Update the program named in the text."}},
	{"sidebyside", []int{33, 35, 59, 63, 72, 78, 80}, known{Ignore, "A program has an error in the description of its libraries", "One of the programs asks for a library that isn't there, or has a badly written manifest file.", "If some program doesn't start, install the Microsoft Visual C++ packages."}},
	{"microsoft-windows-restartmanager", []int{10006, 10010}, known{Ignore, "An installer couldn't close a program", "Some program was in use during an installation or update.", ""}},

	// Services
	{"service control manager", []int{7000, 7001, 7009, 7022, 7024, 7038}, known{Watch, "A service didn't start", "One of the programs working in the background didn't start with the system. Its name is in the text.", "If the program it belongs to works, do nothing. If not, reinstall it."}},
	{"service control manager", []int{7011}, known{Watch, "A service took long to respond", "Windows waited for it for more than 30 seconds. It often happens when the whole computer is overloaded.", "If the computer was slow at that moment, see Optimize, Slowdown."}},
	{"service control manager", []int{7023, 7031, 7034}, known{Watch, "A service closed unexpectedly", "A program working in the background ended because of an error. Windows usually starts it again.", "React when the same service keeps appearing over and over."}},
	{"service control manager", []int{7026}, known{Ignore, "A startup driver didn't load", "It often concerns a driver for hardware this computer doesn't have.", ""}},
	{"service control manager", []int{7030, 7043}, known{Ignore, "A minor note about how a service works", "A service has unusual settings or took longer than usual to close.", ""}},
	{"microsoft-windows-distributedcom", []int{10016}, known{Ignore, "Missing a permission that Windows doesn't need", "The most famous false alarm in the Event Log. Microsoft itself advises ignoring it.", ""}},
	{"microsoft-windows-distributedcom", []int{10005, 10010}, known{Ignore, "A Windows component didn't report in time", "This happens at startup, shutdown and during updates. It usually has no effect.", ""}},
	{"dcom", []int{10016, 10005, 10010}, known{Ignore, "A Windows component didn't report in time", "This happens at startup, shutdown and during updates. It usually has no effect.", ""}},

	// Network and clock
	{"microsoft-windows-dns-client", []int{1014}, known{Watch, "A website's address couldn't be found", "The DNS server didn't respond in time. Single entries mean a brief loss of internet.", "If websites often don't open, change the DNS server or restart the router."}},
	{"tcpip", []int{4199}, known{Act, "Two devices have the same IP address", "Another device on the network uses this computer's address, so the connection may drop.", "Turn on automatic IP addressing or restart the router."}},
	{"tcpip", []int{4231, 4266}, known{Watch, "Network ports ran out", "Programs opened so many connections at once that there was no room for new ones. The internet may have stopped working although the cable and router were fine.", "If it comes back, close programs that open many connections one by one, such as torrents, servers and bots."}},
	{"tcpip", []int{4207}, known{Watch, "One of the network adapters didn't start", "It's often a virtual adapter, for example from a VPN or a virtual machine.", "If the internet works, do nothing."}},
	{"microsoft-windows-dhcp-client", []int{1001, 1002, 1003}, known{Watch, "The router didn't assign an IP address", "The computer got no response from the router.", "If the internet doesn't work, restart the router."}},
	{"microsoft-windows-time-service", []int{36, 47, 129, 134}, known{Ignore, "The clock couldn't be set from the internet", "The time server didn't respond. Windows will try again.", ""}},
	{"schannel", []int{36871, 36874, 36887, 36888}, known{Ignore, "A failed encrypted connection", "Some program and a server couldn't agree on encryption. Usually without effect.", ""}},
	{"e1", []int{27}, known{Watch, "Unplugged network cable", "The Intel network adapter lost its connection. A router restart looks the same.", "If the internet keeps dropping, check the cable."}},
	{"e2", []int{27}, known{Watch, "Unplugged network cable", "The Intel network adapter lost its connection. A router restart looks the same.", "If the internet keeps dropping, check the cable."}},

	// Updates and system security
	{"microsoft-windows-windowsupdateclient", []int{20}, known{Watch, "Failed update", "Windows tried to install something and failed. It usually tries again by itself.", "If it comes back, restart the computer and check Windows Update."}},
	{"microsoft-windows-tpm-wmi", []int{1795, 1796, 1801}, known{Watch, "Secure Boot certificates are waiting to be replaced", "Microsoft's old certificates expired in 2026, and this computer doesn't have all the new ones yet. It keeps working, but won't get some boot protections.", "Install Windows updates and check whether the board's manufacturer has released a new BIOS."}},
	{"microsoft-windows-security-spp", []int{8198, 1014, 8200}, known{Watch, "The Windows license couldn't be checked", "Windows couldn't connect to the activation server.", "Check in Settings, Activation, whether Windows is active."}},
	{"microsoft-windows-windows firewall with advanced security", []int{2042}, known{Ignore, "The firewall reported an error reading its configuration", "A known Windows 11 mistake. Microsoft confirmed that the firewall works normally and the entry can be ignored.", ""}},
	{"microsoft-windows-certificateservicesclient-certenroll", []int{86, 82}, known{Ignore, "A TPM certificate couldn't be downloaded", "Windows is trying to download a certificate that a home computer doesn't need.", ""}},

	// Known noise
	{"microsoft-windows-user profiles service", []int{1530, 1534}, known{Ignore, "A program held on to settings while signing out", "Windows cleaned it up by itself.", ""}},
	{"microsoft-windows-user profiles service", []int{1511, 1515}, known{Act, "Windows used a temporary profile", "The normal profile didn't load, so changes from such a session disappear after signing out.", "Don't save anything important on the desktop, and restart the computer. If it comes back, the profile is damaged."}},
	{"microsoft-windows-wmi", []int{10, 5605, 5612}, known{Ignore, "A note from WMI", "An internal Windows mechanism rejected some query. No effect for the user.", ""}},
	{"microsoft-windows-perflib", nil, known{Ignore, "A performance counter didn't load", "One of the programs added a counter that Windows can't read.", ""}},
	{"perflib", nil, known{Ignore, "A performance counter didn't load", "One of the programs added a counter that Windows can't read.", ""}},
	{"esent", []int{454, 455, 489, 490}, known{Ignore, "A Windows database was busy", "A system component couldn't open its file. It usually succeeds a moment later.", ""}},
	{"vss", []int{13, 8193, 8194, 12289, 12292}, known{Watch, "Trouble with a shadow copy", "Restore points and backup programs use this mechanism.", "If you make backups, check whether the last one succeeded."}},
}

type phrased struct {
	pattern *regexp.Regexp
	known
}

var phrasedEntries = []phrased{
	{regexp.MustCompile(`Out of memory: Killed process|oom-kill`), known{Act, "RAM ran out", "The system closed a program to save the rest. Its name is in the text.", "Close programs you aren't using, or turn on swap or zram."}},
	{regexp.MustCompile(`temperature.*throttled|clock throttled`), known{Watch, "The CPU slowed down because of temperature", "The processor got hot and limited its own speed.", "Check for dust, the fans and the thermal paste."}},
	{regexp.MustCompile(`I/O error, dev`), known{Act, "Disk read or write error", "The disk didn't carry out a command. With a USB stick it's enough that someone pulled it out.", "If it's an internal disk, copy important files and check SMART."}},
	{regexp.MustCompile(`(?i)(EXT4-fs|BTRFS|XFS).*(error|corrupt)`), known{Act, "File system error", "The information about files on the partition is inconsistent.", "Copy important files, then check the partition from a live USB stick."}},
	{regexp.MustCompile(`nvme.*(timeout|resetting controller)`), known{Watch, "The NVMe disk didn't respond in time", "The system reconnected to it. The computer may have frozen for a moment.", "If it comes back, update the SSD firmware and check SMART."}},
	{regexp.MustCompile(`ata\d+.*(failed command|link is slow|hard resetting link)`), known{Watch, "Trouble with a SATA disk", "The disk or cable wasn't responding properly.", "Check the SATA cable and SMART."}},
	{regexp.MustCompile(`mce: .*Hardware Error`), known{Act, "Hardware error (MCE)", "The CPU, RAM or motherboard reported an error.", "Restore factory CPU and RAM settings in the BIOS, then run a RAM test."}},
	{regexp.MustCompile(`PCIe Bus Error: severity=Correct`), known{Watch, "Corrected PCI Express error", "The hardware corrected a transfer error at once. Nothing was lost.", "Look into it only when there are hundreds of entries."}},
	{regexp.MustCompile(`NVRM: Xid`), known{Watch, "Error reported by the NVIDIA driver", "A game bug, a driver bug and a fault in the card itself all leave the same entry.", "If games keep closing, update the driver and turn off GPU overclocking."}},
	{regexp.MustCompile(`amdgpu.*(timeout|GPU reset)|i915.*GPU HANG`), known{Watch, "The GPU stopped responding and recovered", "The screen may have gone dark for a moment.", "Update the system. If it started after an update, choose the previous kernel."}},
	{regexp.MustCompile(`soft lockup|hung_task|blocked for more than \d+ seconds`), known{Act, "Part of the system stalled for a long time", "The kernel noticed that something hadn't moved for many seconds.", "See on the Timeline what was running then. The disk or a driver is a common reason."}},
	{regexp.MustCompile(`usb.*(device descriptor read|not accepting address|unable to enumerate)`), known{Watch, "A USB device isn't working properly", "The system couldn't communicate with a USB device.", "Plug it into another port or use another cable."}},
	{regexp.MustCompile(`segfault at|dumped core`), known{Watch, "Program crash", "The program closed because of an error. Its name is in the text.", "If it closes often, see Issues."}},
	{regexp.MustCompile(`Failed to start |Failed with result`), known{Watch, "A service isn't working", "A program working in the background didn't start or ended with an error.", "“systemctl status” with the service name from the text shows the details."}},
	{regexp.MustCompile(`irect firmware load.*failed|failed to load firmware|firmware.*not found`), known{Watch, "Firmware for a device is missing", "A driver is looking for a file that isn't there. It often has an older version to fall back on and keeps working.", "If Wi-Fi or Bluetooth doesn't work, install the linux-firmware package."}},
	{regexp.MustCompile(`authentication failure|FAILED SU`), known{Watch, "Failed sign-in", "Someone entered a wrong password. Usually it's just a typo with sudo.", "Take note if it wasn't you."}},
	{regexp.MustCompile(`ACPI (BIOS )?(Error|Warning|Exception)`), known{Ignore, "A minor BIOS bug", "The board's manufacturer made a mistake in the ACPI tables. Almost every computer has entries like these.", ""}},
	{regexp.MustCompile(`SGX disabled|interrupt took too long|watchdog did not stop|No irq handler for vector|supply .* not found, using dummy`), known{Ignore, "Technical kernel note", "Information for developers, no effect for the user.", ""}},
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

// Disk and network card drivers have families of names: storahci, stornvme, iaStorAC, e1rexpress.
var families = []string{"stor", "iastor", "e1", "e2"}

func matches(source, wanted string) bool {
	return source == wanted || slices.Contains(families, wanted) && strings.HasPrefix(source, wanted)
}
