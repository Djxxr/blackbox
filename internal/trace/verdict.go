package trace

import (
	"fmt"
	"strings"
)

// Do czego należą sterowniki, które najczęściej wychodzą w takich pomiarach.
var known = []struct{ prefix, what, step string }{
	{"nvlddmkm", "sterownik karty NVIDIA", "Zainstaluj najnowszy sterownik karty graficznej, a jeśli kłopot zaczął się po aktualizacji, wróć do poprzedniego."},
	{"amdkmdag", "sterownik karty AMD", "Zainstaluj najnowszy sterownik karty graficznej, a jeśli kłopot zaczął się po aktualizacji, wróć do poprzedniego."},
	{"dxgkrnl", "część Windowsa, która obsługuje grafikę", "Zacznij od sterownika karty graficznej, bo to jego pracę widać w tym miejscu."},
	{"ndis", "część Windowsa, która obsługuje sieć", "Zaktualizuj sterownik karty sieciowej ze strony producenta płyty albo sprawdź, czy kłopot znika po odłączeniu sieci."},
	{"rt640", "sterownik sieci Realtek", "Zaktualizuj go ze strony producenta płyty."},
	{"rtk", "sterownik Realtek", "Zaktualizuj go ze strony producenta płyty."},
	{"storport", "część Windowsa, która obsługuje dyski", "Zobacz stan dysków w Hardware, Disks i sprawdź kable SATA."},
	{"stornvme", "sterownik dysków NVMe", "Zobacz stan dysków w Hardware, Disks."},
	{"storahci", "sterownik dysków SATA", "Zobacz stan dysków w Hardware, Disks i sprawdź kable SATA."},
	{"usbport", "część Windowsa, która obsługuje USB", "Odłącz urządzenia USB poza myszą i klawiaturą i zmierz jeszcze raz."},
	{"usbxhci", "część Windowsa, która obsługuje USB", "Odłącz urządzenia USB poza myszą i klawiaturą i zmierz jeszcze raz."},
	{"hdaudbus", "część Windowsa, która obsługuje dźwięk", "Zaktualizuj sterownik dźwięku."},
	{"wdf01000", "pośrednik, przez który działa wiele sterowników", "Sam nie jest winny. Patrz na następny na liście."},
	{"acpi", "część Windowsa, która rozmawia z BIOS-em", "Zaktualizuj BIOS płyty."},
	{"ntoskrnl", "jądro Windowsa", "Samo rzadko jest winne. Patrz na następny na liście."},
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
		return strings.Replace(fmt.Sprintf("%.1f", value), ".", ",", 1)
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
		add("Komputer stanął %d razy w ciągu %s, najdłużej na %s ms.", len(r.Stalls), length, number(worst.Took))
	} else {
		add("Przez %s komputer ani razu nie stanął na dłużej niż %.0f ms.", length, stallFrom)
	}
	blamed := map[string]int{}
	first, most := "", 0
	for _, stall := range r.Stalls {
		if len(stall.With) > 0 {
			name, _, _ := strings.Cut(stall.With[0], ", czekał ")
			if blamed[name]++; blamed[name] > most {
				first, most = name, blamed[name]
			}
		}
	}
	for _, disk := range r.Disks {
		if disk.Late > 0 {
			who := ""
			if disk.Program != "" {
				who = ", a czekał na niego " + disk.Program
			}
			add("%s odpowiadał ponad %.0f ms %d razy, najdłużej %s ms%s.", disk.Name, lateDisk, disk.Late, number(disk.Longest), who)
		}
	}
	for i, driver := range r.Drivers {
		if i < 3 && driver.Longest >= lateDriver {
			what := ""
			if text := Describe(driver.Name); text != "" {
				what = " (" + text + ")"
			}
			add("%s%s zajmował procesor do %s ms naraz.", driver.Name, what, number(driver.Longest))
		}
	}
	if len(r.Programs) > 0 && r.Programs[0].Waits >= 1 {
		add("%s czekał na dysk łącznie %s s.", r.Programs[0].Name, number(r.Programs[0].Waits))
	}

	switch {
	case first != "":
		verdict.Title = "Przy zacięciach trwał " + first
		if strings.HasPrefix(first, "dysk ") {
			verdict.Title = "Przy zacięciach komputer czekał na " + first
		}
		verdict.Guess = fmt.Sprintf("%d z %d zacięć wypadło dokładnie wtedy. To mocna poszlaka, ale nie dowód, bo jedna przyczyna potrafi zatrzymać kilka rzeczy naraz.", most, len(r.Stalls))
		if strings.HasPrefix(first, "dysk ") {
			verdict.Steps = append(verdict.Steps, "Zobacz stan tego dysku w Hardware, Disks.", "Jeśli to HDD, przenieś z niego system i gry na SSD.")
		} else if step := about(strings.TrimPrefix(first, "sterownik ")).step; step != "" {
			verdict.Steps = append(verdict.Steps, step)
		} else {
			verdict.Steps = append(verdict.Steps, "Poszukaj nazwy tego pliku w sieci. Zwykle od razu widać, do jakiego urządzenia albo programu należy.")
		}
	case len(r.Stalls) > 0:
		verdict.Title = "Komputer stawał, ale nic z mierzonych rzeczy wtedy nie trwało"
		verdict.Guess = "To nie dysk i nie sterownik. Zostaje program, który zajął cały CPU albo RAM. Pokaże go lista poniżej w Slowdown."
	case len(r.Disks) > 0 && r.Disks[0].Longest >= badDisk:
		verdict.Title = r.Disks[0].Name + " bywa bardzo wolny"
		verdict.Guess = "Zacięcia akurat nie było, ale takie opóźnienia dysku potrafią je powodować."
		verdict.Steps = append(verdict.Steps, "Zobacz stan tego dysku w Hardware, Disks.")
	case len(r.Drivers) > 0 && r.Drivers[0].Longest >= badDriver:
		verdict.Title = r.Drivers[0].Name + " na chwilę blokuje procesor"
		verdict.Guess = "Zwykle nie widać tego w oknach, ale w grze i przy dźwięku może dawać trzaski albo przycięcia."
		if step := about(r.Drivers[0].Name).step; step != "" {
			verdict.Steps = append(verdict.Steps, step)
		}
	default:
		verdict.Title = "W tym czasie nic nie blokowało komputera"
		verdict.Guess = "Włącz nagrywanie jeszcze raz i rób to, przy czym zwykle pojawia się freeze."
	}
	return verdict
}
