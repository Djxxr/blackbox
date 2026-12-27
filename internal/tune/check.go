package tune

import (
	"fmt"
	"strings"
	"time"
)

// Display is one monitor. Best is the fastest refresh rate it can do at the current resolution.
type Display struct {
	Name          string
	Width, Height int
	Now, Best     int // Hz
}

// Stick is one RAM stick.
type Stick struct {
	Slot  string
	Size  int // MB
	Speed int // MT/s at which it really runs
	Rated int // MT/s it allows by its own description
	Basic int // MT/s from which an XMP or EXPO profile usually begins; 0 for older types
}

// Device is a device that according to Windows doesn't work as it should.
type Device struct {
	Name     string
	NoDriver bool
	Code     int // the same number as in Device Manager
}

// Facts is everything Check is based on. Zero or nil means that it couldn't be checked.
type Facts struct {
	Displays        []Display
	Sticks          []Stick
	Slots           int
	Uptime          time.Duration
	RestartPending  bool
	PlanSaver       bool
	Portable        bool
	NoPagefile      bool
	MemoryIntegrity *bool
	GameDriverAge   time.Duration
	Broken          []Device
	Updated         time.Time // the last Windows update

	// Blackbox adds this from its own recordings.
	Free         float64 // the share of free space on the system disk
	Hardware     int     // serious hardware issues from the last 2 weeks
	Hot          []string
	FreezeDays   int // on how many of the last 7 days there was a freeze
	IdleStartup  []string
	IdleMemory   int // MB taken by the programs from IdleStartup
	UsualMemory  int // per mille of RAM, usually
	KnownStartup bool
}

type Tone string

const (
	First  Tone = "first"  // deal with this first
	Advice Tone = "advice" // worth improving
	Info   Tone = "info"   // good to know
	Good   Tone = "good"
)

// Finding is one checked point.
type Finding struct {
	ID    string `json:"id"`
	Tone  Tone   `json:"tone"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Link  string `json:"link"` // a place in the window or the name of a system Settings screen
	Label string `json:"label"`
}

const (
	tightDisk    = 0.12
	longUptime   = 7 * 24 * time.Hour
	oldDriver    = 365 * 24 * time.Hour
	fullMemory   = 800
	slowerByHz   = 5
	freezesMany  = 3
	slowerRAM    = 100
	longNoUpdate = 45 * 24 * time.Hour
)

// Check turns facts into a list: what to improve and what is fine.
func (f Facts) Check() []Finding {
	var findings []Finding
	add := func(id string, tone Tone, title, text, link, label string) {
		findings = append(findings, Finding{id, tone, title, text, link, label})
	}
	if f.Hardware > 0 {
		add("stability", First, "Stability first, then speed", "In the last 2 weeks the hardware reported a serious error or there was a Blue Screen. Speeding up an unstable computer only makes the cause harder to find.", "#issues", "See Issues")
	}
	if f.Free > 0 {
		if f.Free < tightDisk {
			add("space", Advice, fmt.Sprintf("The system disk has %.0f%% left", f.Free*100), "An SSD slows down when it's almost full, and Windows needs spare room for updates and temporary files. At least 15% is good to have.", "#optimize/storage", "Free up space")
		} else {
			add("space", Good, "The system disk has room to spare", fmt.Sprintf("%.0f%% is free.", f.Free*100), "", "")
		}
	}
	fine := 0
	for _, display := range f.Displays {
		if display.Best-display.Now >= slowerByHz {
			add("refresh:"+display.Name, Advice, fmt.Sprintf("Monitor %s runs at %d Hz but can do %d Hz", display.Name, display.Now, display.Best),
				fmt.Sprintf("At %d×%d you can turn on a higher refresh rate. It's the most visible change on this whole list and costs nothing.", display.Width, display.Height), "ms-settings:display-advanced", "Open display settings")
		} else {
			fine++
		}
	}
	if fine > 0 && fine == len(f.Displays) {
		var list []string
		for _, display := range f.Displays {
			list = append(list, fmt.Sprintf("%s: %d×%d, %d Hz", display.Name, display.Width, display.Height, display.Now))
		}
		add("refresh", Good, "The screen's refresh rate is at its highest", strings.Join(list, "; ")+".", "", "")
	}
	f.memory(add)
	if f.RestartPending {
		add("restart", Advice, "Windows is waiting for a restart", "An update or installer hasn't finished its work. Until then some files are in the old version.", "", "")
	} else if f.Uptime > longUptime {
		add("uptime", Info, fmt.Sprintf("The computer has been running for %d days without a restart", int(f.Uptime.Hours()/24)), "An ordinary “Shut down” with Fast Startup on doesn't count as a restart. If something has become slow, choose “Restart”.", "", "")
	}
	if f.PlanSaver && !f.Portable {
		add("plan", Advice, "A power-saving plan is active", "On a desktop computer it only slows the CPU down.", "#optimize/tuning", "Change the plan")
	}
	if f.NoPagefile {
		add("pagefile", Advice, "The pagefile is turned off", "This is popular advice that does harm. When RAM runs out, programs will close, and a Blue Screen will leave no minidump.", "", "")
	}
	if len(f.Hot) > 0 {
		add("heat", Advice, "Hardware is reaching its temperature limit: "+strings.Join(f.Hot, ", "), "It then slows itself down and no setting will fix that. Cleaning and better airflow will help.", "#hardware/sensors", "See sensors")
	}
	if len(f.IdleStartup) > 0 {
		shown := f.IdleStartup[:min(len(f.IdleStartup), 4)]
		add("startup", Advice, fmt.Sprintf("Start with the system although nobody opens them: %s", strings.Join(shown, ", ")), fmt.Sprintf("They weren't in the foreground once this week, and together take about %d MB of RAM. If they are meant to work in the background, keep them.", f.IdleMemory), "#apps/startup", "Review Startup")
	} else if f.KnownStartup {
		add("startup", Good, "Startup has nothing unnecessary", "The programs that start with the system are light, or you really use them.", "", "")
	}
	if f.FreezeDays >= freezesMany {
		add("freeze", Advice, fmt.Sprintf("There were freezes on %d of the last 7 days", f.FreezeDays), "Before you change anything, see what was running then.", "#optimize/slowdown", "See Slowdown")
	}
	if f.GameDriverAge > oldDriver {
		add("driver", Info, fmt.Sprintf("The GPU driver is over %d months old", int(f.GameDriverAge.Hours()/24/30)), "A newer one makes sense if you play new games or something stutters. If everything works, there is no need to touch it.", "", "")
	}
	f.devices(add)
	if age := time.Since(f.Updated); !f.Updated.IsZero() && age > longNoUpdate {
		add("updates", Advice, fmt.Sprintf("The last Windows update was %d days ago", int(age.Hours()/24)), "Security fixes come out every month. Windows Update also finds missing drivers along the way.", "ms-settings:windowsupdate", "Open Windows Update")
	}
	if f.MemoryIntegrity != nil {
		if *f.MemoryIntegrity {
			add("integrity", Info, "Memory Integrity is on", "It protects the kernel from malicious drivers and costs a few percent of performance in some games. Blackbox doesn't turn it off, because that weakens protection. The decision is yours.", "windowsdefender://coreisolation", "Open Windows Security")
		} else {
			add("integrity", Info, "Memory Integrity is off", "Games lose no performance to it, but the kernel is less protected from malicious drivers.", "windowsdefender://coreisolation", "Open Windows Security")
		}
	}
	return findings
}

func (f Facts) devices(add func(id string, tone Tone, title, text, link, label string)) {
	var missing, broken []string
	for _, device := range f.Broken {
		if device.NoDriver {
			missing = append(missing, device.Name)
		} else {
			broken = append(broken, fmt.Sprintf("%s (code %d)", device.Name, device.Code))
		}
	}
	if len(missing) > 0 {
		add("nodriver", Advice, "Missing drivers: "+strings.Join(missing, ", "), "Start with Windows Update, which has most of them. Get the rest from the board or laptop manufacturer's site, not from driver updater programs.", "ms-settings:windowsupdate", "Open Windows Update")
	}
	if len(broken) > 0 {
		add("broken", Info, "Windows reports a problem with a device: "+strings.Join(broken, ", "), "The code is the same as in Device Manager. If the device works or you don't use it, you can leave it.", "", "")
	}
}

func (f Facts) memory(add func(id string, tone Tone, title, text, link, label string)) {
	if f.UsualMemory >= fullMemory {
		add("memory", Advice, fmt.Sprintf("RAM is usually %d%% full", f.UsualMemory/10), "That leaves too little room. Start by turning off unneeded programs, and if that doesn't help, add RAM.", "#apps/processes", "See what is using it")
	}
	if len(f.Sticks) == 0 {
		return
	}
	total, speeds := 0, map[int]bool{}
	for _, stick := range f.Sticks {
		total += stick.Size
		speeds[stick.Speed] = true
	}
	text := fmt.Sprintf("Sticks: %d, %d GB in total, %d MT/s.", len(f.Sticks), total/1024, f.Sticks[0].Speed)
	switch {
	case len(f.Sticks) == 1 && f.Slots > 1:
		add("ram", Advice, "RAM runs in single channel", text+" A second identical stick will double the bandwidth. You feel it most in games and on an integrated GPU.", "", "")
	case len(speeds) > 1:
		add("ram", Info, "The RAM sticks have different speeds", text+" They all run as slowly as the slowest one.", "", "")
	case f.Sticks[0].Rated > f.Sticks[0].Speed+slowerRAM:
		add("ram", Advice, fmt.Sprintf("RAM runs at %d MT/s but can do %d", f.Sticks[0].Speed, f.Sticks[0].Rated), "Turn on the XMP or EXPO profile in the BIOS. If the computer becomes unstable afterwards, turn it off again.", "", "")
	case !f.Portable && f.Sticks[0].Basic > 0 && f.Sticks[0].Speed <= f.Sticks[0].Basic:
		add("ram", Info, "RAM runs at its base speed", text+" Compare it with the label on the sticks or the box. If it says more, turn on XMP or EXPO in the BIOS. Windows doesn't show the profile itself.", "", "")
	default:
		add("ram", Good, "The RAM sticks work together properly", text, "", "")
	}
}

// basicSpeed is the highest speed without an XMP or EXPO profile at which sticks of a given type usually start (SMBIOS codes).
var basicSpeed = map[byte]int{0x1a: 2666, 0x22: 4800}

// parseSticks reads the description of sticks from SMBIOS tables (structures of type 17).
func parseSticks(data []byte) (sticks []Stick, slots int) {
	for len(data) >= 4 {
		kind, length := data[0], int(data[1])
		if length < 4 || length > len(data) {
			return sticks, slots
		}
		body, rest := data[:length], data[length:]
		// After the structure stand texts ended with zero, and a second zero at the end.
		var texts []string
		for {
			end := strings.IndexByte(string(rest), 0)
			if end < 0 {
				return sticks, slots
			}
			if end == 0 {
				rest = rest[1:]
				if len(texts) == 0 && len(rest) > 0 && rest[0] == 0 {
					rest = rest[1:]
				}
				break
			}
			texts = append(texts, string(rest[:end]))
			rest = rest[end+1:]
		}
		if kind == 17 && length >= 0x17 {
			slots++
			word := func(at int) int { return int(body[at]) | int(body[at+1])<<8 }
			size := word(0x0c)
			if size == 0x7fff && length >= 0x20 {
				size = word(0x1c) | word(0x1e)<<16
			}
			speed := word(0x15)
			if length >= 0x22 && word(0x20) != 0 {
				speed = word(0x20)
			}
			if size > 0 && size != 0xffff && size&0x8000 == 0 {
				stick := Stick{Size: size, Speed: speed, Rated: word(0x15), Basic: basicSpeed[body[0x12]]}
				if name := int(body[0x10]); name > 0 && name <= len(texts) {
					stick.Slot = strings.TrimSpace(texts[name-1])
				}
				sticks = append(sticks, stick)
			}
		}
		data = rest
	}
	return sticks, slots
}
