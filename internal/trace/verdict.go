package trace

import (
	"fmt"
	"strings"
)

// Do czego należą sterowniki, które najczęściej wychodzą w takich pomiarach.
var known = []struct{ prefix, what, step string }{
	{"nvlddmkm", "NVIDIA graphics driver", "Install the latest graphics driver, or go back to the previous one if the trouble started after an update."},
	{"amdkmdag", "AMD graphics driver", "Install the latest graphics driver, or go back to the previous one if the trouble started after an update."},
	{"dxgkrnl", "the part of Windows that handles graphics", "Start with the graphics driver, because its work is what shows up in this place."},
	{"ndis", "the part of Windows that handles the network", "Update the network adapter driver from the board manufacturer's site, or check whether the trouble goes away when the network is unplugged."},
	{"rt640", "Realtek network driver", "Update it from the board manufacturer's site."},
	{"rtk", "Realtek driver", "Update it from the board manufacturer's site."},
	{"storport", "the part of Windows that handles disks", "See disk health in Hardware, Disks and check the SATA cables."},
	{"stornvme", "the NVMe disk driver", "See disk health in Hardware, Disks."},
	{"storahci", "the SATA disk driver", "See disk health in Hardware, Disks and check the SATA cables."},
	{"usbport", "the part of Windows that handles USB", "Unplug USB devices other than the mouse and keyboard and measure again."},
	{"usbxhci", "the part of Windows that handles USB", "Unplug USB devices other than the mouse and keyboard and measure again."},
	{"hdaudbus", "the part of Windows that handles sound", "Update the sound driver."},
	{"wdf01000", "a go-between that many drivers work through", "It isn't to blame itself. Look at the next one on the list."},
	{"acpi", "the part of Windows that talks to the BIOS", "Update the board's BIOS."},
	{"ntoskrnl", "the Windows kernel", "It's rarely to blame itself. Look at the next one on the list."},
}

// Describe mówi, czym jest sterownik. Pusty tekst, gdy nie wiadomo.
func Describe(driver string) string { return about(driver).what }

func about(driver string) (found struct{ prefix, what, step string }) {
	for _, one := range known {
		if strings.HasPrefix(strings.ToLower(driver), one.prefix) {
			return one
		}
	}
	return found
}

func number(value float64) string {
	if value < 10 {
		return fmt.Sprintf("%.1f", value)
	}
	return fmt.Sprintf("%.0f", value)
}

func (r Report) judge() Verdict {
	verdict := Verdict{Facts: []string{}, Steps: []string{}}
	add := func(format string, values ...any) {
		verdict.Facts = append(verdict.Facts, fmt.Sprintf(format, values...))
	}
	length := number(r.Seconds/60) + " min"
	if r.Seconds < 60 {
		length = number(r.Seconds) + " s"
	}
	if len(r.Stalls) > 0 {
		worst := r.Stalls[0]
		for _, stall := range r.Stalls {
			if stall.Took > worst.Took {
				worst = stall
			}
		}
		add("The computer stalled %s in %s, for up to %s ms.", times(len(r.Stalls)), length, number(worst.Took))
	} else {
		add("In %s the computer never stalled for longer than %.0f ms.", length, stallFrom)
	}
	blamed := map[string]int{}
	first, most := "", 0
	for _, stall := range r.Stalls {
		if len(stall.With) > 0 {
			name, _, _ := strings.Cut(stall.With[0], " (waiting: ")
			if blamed[name]++; blamed[name] > most {
				first, most = name, blamed[name]
			}
		}
	}
	for _, disk := range r.Disks {
		if disk.Late > 0 {
			who := ""
			if disk.Program != "" {
				who = ", and " + disk.Program + " was waiting for it"
			}
			add("%s took more than %.0f ms to respond %s, up to %s ms%s.", disk.Name, lateDisk, times(disk.Late), number(disk.Longest), who)
		}
	}
	for i, driver := range r.Drivers {
		if i < 3 && driver.Longest >= lateDriver {
			what := ""
			if text := Describe(driver.Name); text != "" {
				what = " (" + text + ")"
			}
			add("%s%s occupied the processor for up to %s ms at a time.", driver.Name, what, number(driver.Longest))
		}
	}
	if len(r.Programs) > 0 && r.Programs[0].Waits >= 1 {
		add("%s waited for the disk for %s s in total.", r.Programs[0].Name, number(r.Programs[0].Waits))
	}

	switch {
	case first != "":
		verdict.Title = first + " was running during the hitches"
		if strings.HasPrefix(first, "disk ") {
			verdict.Title = "During the hitches the computer was waiting for " + first
		}
		verdict.Guess = fmt.Sprintf("%d of %d hitches happened at exactly that time. It's a strong lead but not proof, because one cause can stop several things at once.", most, len(r.Stalls))
		if strings.HasPrefix(first, "disk ") {
			verdict.Steps = append(verdict.Steps, "See the health of this disk in Hardware, Disks.", "If it's an HDD, move the system and games to an SSD.")
		} else if step := about(strings.TrimPrefix(first, "driver ")).step; step != "" {
			verdict.Steps = append(verdict.Steps, step)
		} else {
			verdict.Steps = append(verdict.Steps, "Look up the name of this file online. It's usually clear right away which device or program it belongs to.")
		}
	case len(r.Stalls) > 0:
		verdict.Title = "The computer stalled, but nothing that was measured was running then"
		verdict.Guess = "It isn't the disk or a driver. That leaves a program that took all the CPU or RAM. The list below in Slowdown will show it."
	case len(r.Disks) > 0 && r.Disks[0].Longest >= badDisk:
		verdict.Title = r.Disks[0].Name + " is very slow at times"
		verdict.Guess = "There was no hitch this time, but disk delays like these can cause them."
		verdict.Steps = append(verdict.Steps, "See the health of this disk in Hardware, Disks.")
	case len(r.Drivers) > 0 && r.Drivers[0].Longest >= badDriver:
		verdict.Title = r.Drivers[0].Name + " blocks the processor for moments at a time"
		verdict.Guess = "You usually don't notice it in ordinary windows, but in games and with sound it can cause crackling or stutters."
		if step := about(r.Drivers[0].Name).step; step != "" {
			verdict.Steps = append(verdict.Steps, step)
		}
	default:
		verdict.Title = "Nothing blocked the computer during this time"
		verdict.Guess = "Start recording again and do what usually brings on the freeze."
	}
	return verdict
}

func times(count int) string {
	if count == 1 {
		return "once"
	}
	return fmt.Sprintf("%d times", count)
}
