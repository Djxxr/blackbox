package diagnose

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"blackbox/internal/deep"
	"blackbox/internal/events"
	"blackbox/internal/sensors"
)

// incident is the material for one explanation: the newest occurrence and what is known about earlier ones.
type incident struct {
	Evidence
	last  events.Event
	all   []events.Event
	count int
	first time.Time
}

type rule struct {
	area    Area
	part    Part
	weight  Weight
	explain func(*Issue, incident)
}

var rules map[events.Type]rule

func init() { // separately, because the rules use the same map
	rules = map[events.Type]rule{
		events.PowerLoss:     {Shutdowns, Power, Notable, powerLoss},
		events.BlueScreen:    {Shutdowns, System, Serious, blueScreen},
		events.AppCrash:      {Programs, System, Notable, appCrash},
		events.AppHang:       {Programs, System, Notable, appHang},
		events.OutOfMemory:   {Programs, RAM, Notable, outOfMemory},
		events.ServiceCrash:  {Programs, System, Minor, serviceCrash},
		events.GraphicsReset: {Hardware, GPU, Notable, graphicsReset},
		events.DiskBad:       {Hardware, Disk, Serious, diskBad},
		events.DiskErrors:    {Hardware, Disk, Notable, diskErrors},
		events.FilesDamaged:  {Hardware, Disk, Serious, filesDamaged},
		events.HardwareError: {Hardware, Board, Serious, hardwareError},
		events.HardwareFixed: {Hardware, Board, Minor, hardwareFixed},
		events.UpdateFailed:  {Updates, System, Minor, updateFailed},
	}
}

const (
	often        = 3                  // this many repeats turn a coincidence into a pattern
	busy         = 800                // per mille
	fullMemory   = 940                // per mille
	hot          = 85                 // degrees of the graphics card
	choking      = 500                // milliseconds of sample delay
	freshReading = 5 * time.Minute    // an older sample no longer describes the moment of the crash
	recently     = 3 * 24 * time.Hour // a change older than this is rather not the spark
	copyFirst    = "First copy important files to another disk or the cloud. Only then check and repair."
	coincidence  = "A match in time is a lead, not proof."
)

func (i incident) counted(issue *Issue) {
	if i.count > 1 {
		issue.Facts = append(issue.Facts, fmt.Sprintf("Recorded %s, first %s, last %s.", times(i.count), moment(i.first), moment(i.last.Time)))
	} else {
		issue.Facts = append(issue.Facts, fmt.Sprintf("Recorded once, %s.", moment(i.last.Time)))
	}
}

func (i incident) window() (earliest, at time.Time) { return Window(i.Events, i.last) }

// Window says which samples can describe the event. The system records a sudden power-off only
// after being turned on again, so the time between the last two boots counts.
func Window(known []events.Event, event events.Event) (earliest, at time.Time) {
	at = event.Time
	if event.Type != events.PowerLoss && event.Type != events.BlueScreen {
		return at.Add(-freshReading), at
	}
	for _, other := range slices.Backward(known) {
		if other.Type != events.Started || other.Time.After(event.Time) {
			continue
		}
		if at.Equal(event.Time) && event.Time.Sub(other.Time) < sameCrash {
			at = other.Time // the boot after the power-off, everything later is new work
			continue
		}
		return other.Time, at
	}
	return at.Add(-24 * time.Hour), at
}

// beside looks for another entry from the same moment. Two traces of one event mean more than each alone.
func (i incident) beside(kinds ...events.Type) (events.Event, bool) {
	for _, event := range slices.Backward(i.Events) {
		if slices.Contains(kinds, event.Type) && event.Time.Sub(i.last.Time).Abs() < sameCrash {
			return event, true
		}
	}
	return events.Event{}, false
}

// blamesHardware adds a hardware error recorded together with the power-off.
func (i incident) blamesHardware(issue *Issue) bool {
	found, known := i.beside(events.HardwareError)
	if known {
		issue.Facts = append(issue.Facts, "At almost the same moment, "+moment(found.Time)+", the system also recorded a serious hardware error.")
		issue.Causes = append(issue.Causes, Cause{"Hardware: CPU, RAM, motherboard or power supply", Strong,
			"The hardware itself reported a serious error, and such an error can turn the computer off at once."})
	}
	return known
}

// measured adds what Blackbox measured just before the event.
func (i incident) measured(issue *Issue) (Reading, bool) {
	if i.Before == nil {
		return Reading{}, false
	}
	reading, known := i.Before(i.window())
	if !known {
		issue.Facts = append(issue.Facts, "Blackbox wasn't recording at that moment, so there are no measurements.")
		return reading, false
	}
	parts := []string{"CPU " + share(reading.CPU), "RAM " + share(reading.Mem), "disk " + share(reading.Disk)}
	if reading.GPU >= 0 {
		card := "GPU " + share(reading.GPU)
		if reading.GPUTemp > 0 {
			card += fmt.Sprintf(" and %d°C", reading.GPUTemp)
		}
		parts = append(parts, card)
	}
	text := "Last minute of measurements: " + strings.Join(parts, ", ") + "."
	if reading.Front != "" {
		text += " On screen: " + plain(reading.Front) + "."
	}
	issue.Facts = append(issue.Facts, text)
	i.sensed(issue, reading.Sensors)
	return reading, true
}

// sensed adds the sensors from the last minute. A voltage out of range is a lead, because board sensors can be badly scaled.
func (i incident) sensed(issue *Issue, readings []sensors.Reading) {
	var parts []string
	if hottest, known := sensors.Hottest(readings, sensors.CPU); known {
		parts = append(parts, "CPU "+decimal(hottest.Value)+"°C")
		if hottest.Value >= hottest.Limit() {
			issue.Causes = append(issue.Causes, Cause{"CPU overheating", Possible, "A moment earlier the CPU was at " + decimal(hottest.Value) + "°C."})
		}
	}
	for _, reading := range readings {
		least, most, rail := reading.Rail()
		if !rail {
			continue
		}
		parts = append(parts, "+12V rail "+volts(reading.Value))
		if reading.Value < least || reading.Value > most {
			issue.Causes = append(issue.Causes, Cause{"Power supply", Possible,
				"The 12 V rail was at " + volts(reading.Value) + ", and the normal range is " + volts(least) + " to " + volts(most) + ". Board sensors can be inaccurate, so check with a multimeter or in the BIOS."})
		}
	}
	if len(parts) > 0 {
		issue.Facts = append(issue.Facts, "Sensors right before: "+strings.Join(parts, ", ")+".")
	}
}

// changed looks for changes in the last days before the first occurrence. A later change couldn't have been the cause.
func (i incident) changed(issue *Issue, related func(Change) bool, what string) {
	var found []string
	for _, change := range i.Changes {
		if change.Time.Before(i.first) && i.first.Sub(change.Time) < recently && related(change) {
			found = append(found, strings.TrimSpace(change.Title+" "+change.Detail)+" ("+moment(change.Time)+")")
		}
	}
	if len(found) == 0 {
		return
	}
	found = slices.Compact(found)
	if len(found) > 3 {
		found = found[len(found)-3:]
	}
	issue.Causes = append(issue.Causes, Cause{
		Text: what, Strength: Possible,
		Why: "Shortly before the first time, these changed: " + strings.Join(found, "; ") + ". " + coincidence,
	})
}

// Drivers, the kernel and large system updates. Daily Defender definitions don't match here on purpose.
var driverWords = regexp.MustCompile(`(?i)\b(nvidia|geforce|radeon|amd|intel|realtek|mesa|linux|driver)\b|sterownik|jądr|zbiorcza|cumulative`)

func aboutDrivers(change Change) bool {
	return driverWords.MatchString(change.Title + " " + change.Detail)
}

func aboutProgram(program string) func(Change) bool {
	name := strings.ToLower(plain(program))
	return func(change Change) bool {
		return len(name) >= 3 && strings.Contains(strings.ToLower(change.Title+" "+change.Detail), name)
	}
}

// memoryTest and further steps depend on the system, because the tools differ.
func (i incident) memoryTest() string {
	if i.Windows {
		return "Run a RAM test: type “Windows Memory Diagnostic” in the Start menu. The computer will restart, and the test doesn't touch your files."
	}
	return "Run a RAM test with MemTest86+ from a USB stick. The test doesn't touch your files."
}

func (i incident) diskTest() string {
	if i.Windows {
		return "See disk health in Hardware, Disks. If a disk is silent, Deep scan can read it. It only reads and changes nothing."
	}
	return "Check disk health with “sudo smartctl -a /dev/NAME” from the smartmontools package. It only reads and changes nothing."
}

func (i incident) graphicsDriver() string {
	if i.Windows {
		return "Install the current GPU driver from the manufacturer's site. If the issue started after an update, go back to the previous one: Device Manager, GPU, Properties, Driver, “Roll Back Driver”."
	}
	return "Update the system together with the GPU driver. If the issue started after an update, boot the previous kernel from the boot menu."
}

func powerLoss(issue *Issue, i incident) {
	issue.Title = "Sudden power-off"
	issue.Meaning = "The system stopped abruptly instead of shutting down step by step. It noticed only at the next start, so the time of the entry is when the computer was turned back on."
	i.counted(issue)
	hardwareFailed := i.blamesHardware(issue)
	held := i.last.Field("LongPowerButtonPressDetected") == "true" || !slices.Contains([]string{"", "0"}, i.last.Field("PowerButtonTimestamp"))
	if held {
		issue.Facts = append(issue.Facts, "The system recorded the power button being used.")
	}
	if state := i.last.Field("SleepInProgress"); state != "" && state != "0" && state != "false" {
		issue.Facts = append(issue.Facts, "The computer was going to sleep or waking up at the time.")
		issue.Causes = append(issue.Causes, Cause{"Trouble with sleep", Possible, "The power-off came while going to sleep or waking up."})
	}
	reading, known := i.measured(issue)
	if known {
		issue.Facts = append(issue.Facts, "The last measurement is from "+moment(reading.Last)+". Then the recording breaks off.")
	}
	frozen := Cause{"A hang, then a power-off with the button", Weak, "It looks the same in the log, but nothing concrete points to it."}
	switch {
	case held:
		frozen.Strength, frozen.Why = Strong, "The system recorded the power button, and people usually hold it when the computer doesn't respond."
	case known && reading.Lag >= choking:
		frozen.Strength, frozen.Why = Possible, "Right before the recording ended, the computer was responding with a delay."
	}
	issue.Causes = append(issue.Causes, frozen,
		Cause{"A power cut or an unplugged cable", Possible, "The simplest explanation for a single power-off. The log can neither confirm nor rule it out."})
	if hardwareFailed {
		issue.Weight = Serious
		issue.Causes[len(issue.Causes)-1] = Cause{"A power cut or an unplugged cable", Weak, "A power cut alone usually leaves no hardware error entry."}
	}
	heat := Cause{"Power supply or overheating", Weak, "There are no signs of it, but such power-offs leave no entry about the cause."}
	loaded := known && (reading.CPU >= busy || reading.GPU >= busy)
	switch {
	case known && reading.GPUTemp >= hot:
		heat.Strength, heat.Why = Possible, fmt.Sprintf("The GPU was at %d°C a moment earlier.", reading.GPUTemp)
	case loaded && i.count >= often:
		heat.Strength, heat.Why = Possible, "The computer was under heavy load, and such power-offs keep happening."
	case loaded:
		heat.Why = "The computer was under heavy load then, but that isn't enough to settle anything."
	}
	issue.Causes = append(issue.Causes, heat)
	issue.Steps = []string{
		"Think back to that moment: did the lights go out, or did the computer freeze and someone hold the button? That settles the most.",
		"If it happens under load, check that the fans spin and that there is no dust inside.",
		"Check the power cable and the power strip. If the power-offs keep coming back, try another power supply.",
	}
	issue.Unknown = "After a sudden power-off the system has no time to save the reason, so the cause can't be established for certain here."
	if i.count >= often {
		issue.Weight = Serious
	}
}

func blueScreen(issue *Issue, i incident) {
	known, found := stopCodes[i.last.Code]
	issue.Title = "Blue Screen, stop code " + i.last.Code
	issue.Meaning = "Windows hit an error where carrying on risked damaging data, so it stopped on purpose."
	i.counted(issue)
	if found {
		issue.Title = "Blue Screen: " + known.name
		issue.Meaning += " " + known.meaning
		issue.Facts = append(issue.Facts, fmt.Sprintf("The stop code is %s, meaning %s.", i.last.Code, known.name))
	} else {
		issue.Facts = append(issue.Facts, "The stop code is "+i.last.Code+". Blackbox has no description for it.")
	}
	for _, event := range slices.Backward(i.all) {
		if path := event.Field("param2"); path != "" {
			issue.Facts = append(issue.Facts, "Windows saved a memory dump: "+path+".")
			break
		}
	}
	i.measured(issue)
	i.suspect(issue)
	i.minidump(issue)

	if known.suspect != hardware || !found {
		i.blamesHardware(issue)
	}
	why := "This code usually points to that, but it can have other causes too."
	switch {
	case !found:
	case known.suspect == graphics:
		issue.Causes = append(issue.Causes, Cause{"GPU driver or the GPU itself", Strong, "This stop code concerns the GPU directly."})
		issue.Steps = append(issue.Steps, i.graphicsDriver())
	case known.suspect == memory:
		issue.Causes = append(issue.Causes, Cause{"RAM", Possible, why}, Cause{"A driver that overwrote someone else's memory", Possible, "Gives exactly the same code."})
		issue.Steps = append(issue.Steps, i.memoryTest())
	case known.suspect == disk:
		issue.Causes = append(issue.Causes, Cause{"The disk or its connection", Possible, why})
		issue.Steps = append(issue.Steps, copyFirst, i.diskTest())
	case known.suspect == hardware:
		issue.Causes = append(issue.Causes, Cause{"Hardware: CPU, RAM, motherboard or power supply", Strong, "This stop code appears when the hardware itself reports an error."},
			Cause{"Overclocking or undervolting", Possible, "A common reason for this code on computers with changed settings."})
		issue.Steps = append(issue.Steps, "If the CPU, RAM or GPU is overclocked, go back to factory settings. For RAM that includes the XMP or EXPO profile.", i.memoryTest())
	case known.suspect == systemFiles:
		issue.Causes = append(issue.Causes, Cause{"Damaged Windows files or disk", Possible, why})
		issue.Steps = append(issue.Steps, i.diskTest(), "Check system files with “sfc /scannow” in a terminal opened as administrator. It repairs damaged Windows files and doesn't touch yours.")
	default:
		issue.Causes = append(issue.Causes, Cause{"The driver of some device", Possible, why}, Cause{"RAM", Weak, "Faulty RAM can produce almost any stop code."})
	}
	i.changed(issue, aboutDrivers, "A recent update or new driver")
	issue.Steps = append(issue.Steps,
		"Unplug hardware added in recent days and see whether the issue comes back.",
		"Install pending Windows and driver updates.")
	issue.Unknown = "The code says what the system stopped on, not who is to blame. A minidump can point to the driver. Blackbox reads it during Deep scan, and Microsoft's WinDbg does it in more detail."
}

// minidump adds what Deep scan read from the dump file.
// Parts of Windows that fall over on bad data from someone else. They are rarely to blame themselves.
var windowsOwn = regexp.MustCompile(`(?i)^(ntoskrnl|ntkrnl.*|hal|win32k.*|ntfs|fltmgr|tcpip|ndis|dxgkrnl|dxgmms\d*|storport|stornvme|storahci|volsnap|disk|classpnp|wdf01000|ci|cng|clfs)\.(sys|exe|dll)$`)

// suspect adds the driver that Windows itself linked with this Blue Screen.
func (i incident) suspect(issue *Issue) {
	found, known := i.beside(events.Suspect)
	if !known {
		return
	}
	driver := found.Module
	issue.Facts = append(issue.Facts, "Windows itself named a driver that is probably related: "+driver+".")
	switch {
	case strings.EqualFold(driver, "ntfs.sys"):
		issue.Causes = append(issue.Causes, Cause{"A disk, RAM or driver that corrupted data", Possible,
			"Ntfs.sys is the part of Windows that handles files on the disk. It is usually fine itself and trips over bad data."})
		issue.Steps = append(issue.Steps, i.diskTest(), i.memoryTest())
	case windowsOwn.MatchString(driver):
		issue.Facts = append(issue.Facts, driver+" belongs to Windows itself, so this doesn't point to the culprit.")
	default:
		issue.Causes = append(issue.Causes, Cause{"Driver " + driver, Strong, "Windows itself named it. It's the system's suspicion, not a verdict."})
		issue.Steps = append(issue.Steps, "Look up what "+driver+" belongs to, and update or uninstall that program or driver.")
	}
}

func (i incident) minidump(issue *Issue) {
	if i.Deep == nil {
		return
	}
	for _, dump := range i.Deep.Dumps {
		if dump.Code != i.last.Code || dump.Time.Sub(i.last.Time).Abs() > sameCrash {
			continue
		}
		switch {
		case dump.Module == "":
			issue.Facts = append(issue.Facts, "Deep scan read "+dump.File+", but the file doesn't name a driver.")
		case dump.Kernel:
			issue.Facts = append(issue.Facts, "According to "+dump.File+", the error occurred in "+dump.Module+", which is Windows itself. That doesn't point to the culprit.")
		default:
			issue.Facts = append(issue.Facts, "According to "+dump.File+", the error occurred in "+dump.Module+".")
			issue.Causes = append(issue.Causes, Cause{"Driver " + dump.Module, Strong, "The error address lies in this file. It may still have received bad data from something else."})
			issue.Steps = append(issue.Steps, "Look up what "+dump.Module+" belongs to, and update or uninstall that program or driver.")
		}
		return
	}
}

func appCrash(issue *Issue, i incident) {
	name := plain(i.last.Program)
	issue.Title = "Crash: " + name
	issue.Meaning = "The program hit an error it couldn't handle, and the system closed it. The rest of the computer kept working."
	i.counted(issue)
	if meaning := exceptions[i.last.Code]; meaning != "" {
		issue.Facts = append(issue.Facts, fmt.Sprintf("The error code is %s: %s.", i.last.Code, meaning))
	} else if i.last.Code != "" && i.last.Code != "0x0" {
		issue.Facts = append(issue.Facts, "The error code is "+i.last.Code+". Blackbox has no description for it.")
	}
	module := i.last.Module
	same := 0
	for _, event := range i.all {
		if strings.EqualFold(event.Module, module) {
			same++
		}
	}
	if module != "" {
		text := "The error occurred in " + module
		if len(i.all) > 1 {
			text += fmt.Sprintf(" (%d of %d cases)", same, len(i.all))
		}
		issue.Facts = append(issue.Facts, text+".")
	}
	reading, known := i.measured(issue)

	if known && reading.Mem >= fullMemory {
		issue.Causes = append(issue.Causes, Cause{"RAM ran out", Possible, "Right before the crash, RAM was " + share(reading.Mem) + " full."})
		issue.Steps = append(issue.Steps, "Close other programs, especially the browser, and see whether the crash comes back.")
	}
	lower := strings.ToLower(module)
	switch {
	case graphicsModule(module):
		strength := Possible
		if same >= often {
			strength = Strong
		}
		issue.Causes = append(issue.Causes, Cause{"GPU driver", strength, "The crash happened in a file that belongs to the GPU driver. The program may also have given it bad data."})
		issue.Steps = append(issue.Steps, i.graphicsDriver())
	case strings.EqualFold(module, i.last.Program):
		issue.Causes = append(issue.Causes, Cause{"An error in the program itself", Possible, "The crash happened in its own file, not someone else's."})
	case lower != "" && !slices.Contains(systemModules, lower):
		issue.Causes = append(issue.Causes, Cause{"Plugin or library " + module, Possible, "The error occurred in this file, although it may only have received bad data from the program."})
	}
	if i.last.Code == "0xc0000006" {
		issue.Causes = append(issue.Causes, Cause{"Disk", Possible, "This code means that part of the program couldn't be read from the disk."})
		issue.Steps = append(issue.Steps, i.diskTest())
	}
	i.changed(issue, func(change Change) bool {
		return aboutProgram(i.last.Program)(change) || graphicsModule(module) && aboutDrivers(change)
	}, "A recent system change")
	if len(issue.Causes) == 0 {
		issue.Causes = append(issue.Causes, Cause{"A bug in the program or damaged program files", Weak, "The most common reason, but the entry doesn't point to anything concrete."})
	}
	issue.Steps = append(issue.Steps,
		"Update the program. For Steam games also use “Verify integrity of game files”.",
		"Turn off plugins, overlays and mods, then turn them back on one at a time.")
	if i.count >= often {
		issue.Steps = append(issue.Steps, "The crash keeps happening, so it's worth reporting to the authors. “Prepare report” collects the details they need.")
	}
	issue.Unknown = "The entry says where the crash happened. The cause may have arisen earlier and somewhere else."
}

func appHang(issue *Issue, i incident) {
	issue.Title = plain(i.last.Program) + " stopped responding"
	issue.Meaning = "The program's window stopped responding for a while and was closed. It doesn't have to be a crash, because the program may have been waiting for something."
	stuck := i.last.Source == "system kernel" // on Linux the kernel notices it, not the desktop
	if stuck {
		issue.Meaning = "The Linux kernel noticed that this program had been stuck for about two minutes and couldn't even be closed. It was most likely waiting for a disk or a network drive."
	}
	i.counted(issue)
	reading, known := i.measured(issue)
	if stuck {
		issue.Causes = append(issue.Causes, Cause{"A disk or network drive that doesn't answer", Possible, "The kernel reports a program like this only when it waits for something outside the processor."})
	}
	if known && reading.Disk >= busy {
		issue.Causes = append(issue.Causes, Cause{"Busy disk", Possible, "Right before that the disk was working at " + share(reading.Disk) + "."})
	}
	if known && reading.Mem >= fullMemory {
		issue.Causes = append(issue.Causes, Cause{"RAM ran out", Possible, "Right before that RAM was " + share(reading.Mem) + " full."})
	}
	if known && reading.CPU >= busy {
		issue.Causes = append(issue.Causes, Cause{"Busy CPU", Possible, "Right before that the CPU was working at " + share(reading.CPU) + "."})
	}
	i.changed(issue, aboutProgram(i.last.Program), "A recent program update")
	if len(issue.Causes) == 0 {
		issue.Causes = append(issue.Causes, Cause{"The program was waiting for something or had a bug", Weak, "Nothing in the measurements or changes explains the hang."})
	}
	issue.Steps = []string{
		"Next time wait a minute before closing it. With large files a program often recovers.",
		"Update the program and try turning off its plugins.",
		"Look at that moment on the Timeline: you can see what else was running.",
	}
	if stuck {
		issue.Steps = []string{
			"Check the health of the disks in Hardware, Disks.",
			"If you use a network drive or a USB disk, check that it is connected and answers.",
			"Look at that moment on the Timeline: you can see what else was running.",
		}
	}
	issue.Unknown = "The system records that a program wasn't responding, but not what it was waiting for."
}

func outOfMemory(issue *Issue, i incident) {
	issue.Title = "RAM ran out, the system closed " + i.last.Program
	issue.Meaning = "RAM ran out and the system closed a program so the whole computer wouldn't stop."
	i.counted(issue)
	i.measured(issue)
	issue.Causes = []Cause{
		{"Too many programs open at once", Possible, "The system usually picks the program that takes the most, not necessarily the one to blame."},
		{"A memory leak in some program", Possible, "The Timeline shows it if RAM use grew slowly over a longer time."},
	}
	issue.Steps = []string{"Look at that moment on the Timeline and check what was taking the most RAM.", "Close programs you aren't using. If it keeps coming back, a larger swap file or more RAM will help."}
	issue.Unknown = "The entry names the program that was closed, not the one that used up the RAM."
}

func serviceCrash(issue *Issue, i incident) {
	issue.Title = "Service crash: " + i.last.Program
	issue.Meaning = "A program working in the background ended unexpectedly. Windows usually starts it again and nothing is visible."
	i.counted(issue)
	i.changed(issue, aboutProgram(i.last.Program), "A recent update")
	if len(issue.Causes) == 0 {
		issue.Causes = []Cause{{"A bug in the program the service belongs to", Weak, "The entry gives no reason."}}
	}
	issue.Steps = []string{"If everything works, do nothing. Single cases are normal.", "If it keeps coming back, update or reinstall the program this service belongs to."}
	issue.Unknown = "The system recorded only that the service ended."
}

func graphicsReset(issue *Issue, i incident) {
	issue.Title = "GPU driver reset"
	issue.Meaning = "The GPU didn't respond in time and the system restarted its driver (TDR). You usually see a black screen for a second, or the game crashes."
	if strings.Contains(i.last.Detail, "Xid") { // the NVIDIA driver on Linux records very different errors this way, harmless ones too
		issue.Title = "NVIDIA driver error (Xid)"
		issue.Meaning = "The driver recorded a GPU error. The number after the word Xid says which one, and NVIDIA's documentation describes it."
	}
	i.counted(issue)
	reading, known := i.measured(issue)
	issue.Causes = append(issue.Causes, Cause{"GPU driver", Possible, "The most common reason for an entry like this."})
	unstable := Cause{"Overclocking, power delivery or a worn GPU", Weak, "Nothing points to it directly."}
	if i.count >= often {
		unstable.Strength, unstable.Why = Possible, "The issue keeps happening."
	}
	issue.Causes = append(issue.Causes, unstable)
	if known && reading.GPUTemp >= hot {
		issue.Causes = append(issue.Causes, Cause{"GPU overheating", Possible, fmt.Sprintf("The GPU was at %d°C a moment earlier.", reading.GPUTemp)})
	}
	i.changed(issue, aboutDrivers, "A recent driver change")
	issue.Steps = []string{i.graphicsDriver(), "If the GPU is overclocked, restore factory settings.", "Check that the GPU fans spin and are free of dust."}
	issue.Unknown = "A game bug, a driver bug and a fault in the GPU itself all leave the same entry."
}

func diskBad(issue *Issue, i incident) {
	issue.Title = "Bad sector on the disk"
	issue.Meaning = "The disk couldn't read or write a piece of data. It may be a single spot, but it may also be the beginning of the end for the disk."
	i.counted(issue)
	issue.device(i)
	issue.Causes = []Cause{{"A worn or damaged disk", Strong, "The entry comes from the disk itself."}}
	issue.Steps = []string{copyFirst, i.diskTest(), "If the program shows poor health or the entries keep coming back, replace the disk."}
	issue.Unknown = "It isn't known which files lie in that spot or how fast it will get worse."
}

func diskErrors(issue *Issue, i incident) {
	issue.Title = "Disk timeout"
	issue.Meaning = "The system asked the disk for data and didn't get it in time, or got an error. The computer may have frozen briefly."
	i.counted(issue)
	issue.device(i)
	i.measured(issue)
	aging := Cause{"The disk is wearing out", Possible, "Disk trouble often starts this way, but a single entry settles nothing."}
	if i.count >= often {
		aging.Why = "The entry keeps repeating."
		issue.Weight = Serious
	}
	issue.Causes = []Cause{aging,
		{"Cable, adapter or port", Possible, "Leaves the same entries, especially with external and SATA disks."},
		{"An unplugged USB stick or portable drive", Weak, "Pulling it out while in use leaves a similar trace."}}
	issue.Steps = []string{copyFirst, i.diskTest(), "Reseat or replace the disk cable, and plug a portable drive into another port."}
	issue.Unknown = "The entry names the device, but doesn't say whether the disk or the connection is to blame."
}

func filesDamaged(issue *Issue, i incident) {
	issue.Title = "Damaged file system"
	issue.Meaning = "The disk's index of files is inconsistent somewhere. Some files may not open."
	i.counted(issue)
	issue.device(i)
	issue.Causes = []Cause{
		{"A sudden power-off during a write", Possible, "The most common reason. Check whether the list also has a sudden power-off from that time."},
		{"A damaged disk", Possible, "The entry doesn't rule it out."}}
	issue.Steps = []string{copyFirst, i.diskTest()}
	if i.Windows {
		issue.Steps = append(issue.Steps, "Then check the disk: File Explorer, right-click the disk, Properties, Tools, Check. A repair changes data on the disk, so make the copy first.")
	} else {
		issue.Steps = append(issue.Steps, "Then check the file system from a Linux USB stick. A repair changes data on the disk, so make the copy first.")
	}
	issue.Unknown = "It isn't known which files this affects."
}

func hardwareError(issue *Issue, i incident) {
	issue.Title = "Hardware error (WHEA)"
	issue.Meaning = "The CPU, RAM or motherboard told the system about an error that couldn't be corrected."
	i.counted(issue)
	if other, known := i.beside(events.PowerLoss, events.BlueScreen); known {
		issue.Facts = append(issue.Facts, "At almost the same moment, "+moment(other.Time)+", the system recorded: "+strings.ToLower(other.Title)+".")
	}
	i.measured(issue)
	issue.Causes = []Cause{
		{"Overclocking or undervolting", Possible, "A common reason on computers with changed CPU or RAM settings."},
		{"A damaged component or power supply", Possible, "The entry comes straight from the hardware."}}
	issue.Steps = []string{"Restore factory CPU and RAM settings in the BIOS, and turn off the XMP or EXPO profile too.", i.memoryTest(), "Check the temperatures and whether the fans spin."}
	issue.Unknown = "The technical data sometimes shows which device reported the error, but reading it takes experience."
}

func hardwareFixed(issue *Issue, i incident) {
	issue.Title = "Corrected hardware error (WHEA)"
	issue.Meaning = "An error occurred while data was moving inside the computer, and the hardware corrected it at once. Nothing was lost."
	i.counted(issue)
	issue.Causes = []Cause{{"Power saving on the PCI Express link", Possible, "Entries like these most often come from there and are harmless."}, {"A loosely seated card or M.2 drive", Weak, "Worth checking only when there are hundreds of entries."}}
	issue.Steps = []string{"If the computer works well, do nothing.", "If there are very many entries, update the board's BIOS and check that the cards are seated properly."}
	issue.Unknown = "The entry by itself doesn't mean something is failing."
}

func updateFailed(issue *Issue, i incident) {
	issue.Title = "Failed update"
	if name := i.last.Program; name != "" {
		issue.Title += ": " + name
	}
	issue.Meaning = "Windows tried to install something and failed. The system keeps working in the previous version and usually tries again by itself."
	i.counted(issue)
	if i.last.Code != "" && i.last.Code != "0x0" {
		issue.Facts = append(issue.Facts, "The error code is "+i.last.Code+".")
	}
	for _, change := range i.Changes {
		if change.Time.After(i.last.Time) && change.Detail != "" && change.Detail == i.last.Detail {
			issue.Facts = append(issue.Facts, "The same update was installed later, "+moment(change.Time)+".")
			issue.Steps = []string{"Nothing to do, the matter resolved itself."}
			break
		}
	}
	issue.Causes = []Cause{{"An interrupted download or a restart in the middle", Possible, "It most often ends with one failed attempt."}, {"Not enough space on the system disk", Weak, "Overview shows the free space."}}
	if len(issue.Steps) == 0 {
		issue.Steps = []string{"Restart the computer and check for updates in Settings, in Windows Update.", "If the error comes back, look up its code on Microsoft's support site."}
	}
	issue.Unknown = "The code alone rarely says in plain words what went wrong."
}

func (issue *Issue) device(i incident) {
	if i.last.Detail != "" {
		issue.Facts = append(issue.Facts, "Device according to the system: "+i.last.Detail+".")
	}
}

// diskHealth reports disks that say themselves that something is wrong.
func diskHealth(report *deep.Report) []Issue {
	if report == nil {
		return nil
	}
	var issues []Issue
	for _, disk := range report.Disks {
		if !disk.Worrying() {
			continue
		}
		issue := Issue{
			ID: "disk-health:" + strings.ToLower(disk.Name), Area: Hardware, Part: Disk, Weight: Serious, Count: 1,
			Title: "SMART warning: " + disk.Name, Meaning: "The disk keeps its own SMART statistics, and they report a problem.",
			Times: []int64{report.Time.UnixMilli()}, Until: report.Time.UnixMilli(),
			Causes:  []Cause{{"A worn or damaged disk", Strong, "The warning comes from the disk itself."}},
			Steps:   []string{copyFirst, "Plan to replace the disk. Until then don't keep the only copy of anything important on it."},
			Unknown: "SMART doesn't say when the disk will fail. Sometimes it works for a long time, sometimes for a few days.",
		}
		issue.Facts = append(issue.Facts, "Deep scan reading, "+moment(report.Time)+". Status: "+disk.Status+".")
		if disk.Wear != nil {
			issue.Facts = append(issue.Facts, fmt.Sprintf("Wear: %d%%.", *disk.Wear))
		}
		if disk.Errors != nil {
			issue.Facts = append(issue.Facts, fmt.Sprintf("Errors the disk couldn't correct: %d.", *disk.Errors))
		}
		issues = append(issues, issue.complete())
	}
	return issues
}
