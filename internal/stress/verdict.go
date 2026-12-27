package stress

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"blackbox/internal/diagnose"
)

// Verdict to wynik testu zwykłym językiem.
type Verdict struct {
	Title   string           `json:"title"`
	Text    string           `json:"text"`
	Facts   []string         `json:"facts"`
	Causes  []diagnose.Cause `json:"causes"`
	Steps   []string         `json:"steps"`
	Unknown string           `json:"unknown"`
}

const (
	hotCPU  = 90
	sagging = 11.6 // V, norma kończy się na 11,4
)

func (r Result) phase() Phase {
	if r.Phase < len(r.Phases) {
		return r.Phases[r.Phase]
	}
	return Phase{}
}

// Where nazywa etap, na którym test się skończył.
func (r Result) Where() string { return r.phase().Title }

func (r Result) checked() []string {
	var done []string
	for _, phase := range r.Phases {
		if phase.Outcome == "done" {
			done = append(done, phase.Title)
		}
	}
	return done
}

func (r Result) Verdict() Verdict {
	verdict := Verdict{Facts: []string{}, Causes: []diagnose.Cause{}, Steps: []string{}}
	fact := func(format string, values ...any) {
		verdict.Facts = append(verdict.Facts, fmt.Sprintf(format, values...))
	}
	cause := func(strength diagnose.Strength, text, why string) {
		verdict.Causes = append(verdict.Causes, diagnose.Cause{Text: text, Strength: strength, Why: why})
	}
	step := func(steps ...string) { verdict.Steps = append(verdict.Steps, steps...) }

	for _, fault := range r.Faults {
		where := ""
		if fault.Core >= 0 {
			where = fmt.Sprintf(" (wątek CPU nr %d)", fault.Core)
		}
		fact("%s, etap „%s”%s. Razy: %d.", fault.Text, r.title(fault.Phase), where, fault.Count)
	}
	if r.Hardware > 0 {
		fact("W trakcie testu system zapisał błędy sprzętu (WHEA). Razy: %d.", r.Hardware)
	}
	if r.Memory > 0 {
		fact("Sprawdzony RAM: %s GB z %s GB, łącznie przeczytane i zapisane %s GB.", decimal(float64(r.Memory)/1024, 1), decimal(float64(r.Total)/1024, 1), thousands(r.Checked/1024))
	}
	if r.Checks > 0 {
		fact("Porównane obliczenia CPU: %s.", thousands(r.Checks))
	}
	if r.MaxCPU > 0 {
		fact("Najwyższa temperatura CPU: %.0f°C.", r.MaxCPU)
	}
	if r.MaxGPU > 0 {
		fact("Najwyższa temperatura GPU: %.0f°C.", r.MaxGPU)
	}
	if r.Low12 > 0 {
		text := "Najniższe +12 V w trakcie: " + decimal(r.Low12, 2) + " V"
		if r.Idle12 > 0 {
			text += ", przed testem " + decimal(r.Idle12, 2) + " V"
		}
		fact("%s.", text)
	}

	in := func(part string) bool {
		return slices.ContainsFunc(r.Faults, func(fault Fault) bool { return strings.HasPrefix(fault.Phase, part) })
	}
	says := func(text string) bool {
		return slices.ContainsFunc(r.Faults, func(fault Fault) bool { return strings.Contains(fault.Text, text) })
	}
	memory, graphics := says("RAM"), says("GPU") || in("gpu")
	processor := says("obliczeń")
	power := func() {
		if r.Low12 > 0 && r.Low12 < sagging {
			cause(diagnose.Possible, "Zasilacz", fmt.Sprintf("Pod obciążeniem +12 V spadło do %s V.", decimal(r.Low12, 2)))
		}
	}
	switch r.Outcome {
	case Passed:
		verdict.Title = "Test przeszedł bez błędów"
		verdict.Text = "Komputer wytrzymał obciążenie i ani razu się nie pomylił."
		if r.MaxCPU >= hotCPU {
			cause(diagnose.Possible, "Chłodzenie CPU na granicy", fmt.Sprintf("CPU doszedł do %.0f°C. Nie jest to błąd, ale w takiej temperaturze zwykle już zwalnia.", r.MaxCPU))
			step("Wyczyść radiator i sprawdź, czy wentylatory się kręcą.")
		}
		power()
		verdict.Unknown = "Brak błędów nie dowodzi, że komputer jest w pełni stabilny. Rzadki błąd może wyjść dopiero po wielu godzinach. RAM-u zajętego przez system nie da się stąd sprawdzić."
		if slices.Contains(r.Parts, RAM) {
			step("Jeśli Blue Screeny wracają, sprawdź cały RAM programem MemTest86, uruchamianym z pendrive'a.")
		}
	case Failed:
		verdict.Title = "Komputer się pomylił"
		verdict.Text = "Sprawny sprzęt na to samo pytanie zawsze daje tę samą odpowiedź. Tu było inaczej, a takie błędy kończą się crashami, Blue Screenami i uszkodzonymi plikami."
		if len(r.Faults) == 0 {
			verdict.Title, verdict.Text = "Test przeszedł, ale system zapisał błędy sprzętu", "Obliczenia się zgadzały, za to Windows albo kernel zgłosił w tym czasie błędy WHEA."
			cause(diagnose.Possible, "Podkręcenie, XMP albo zużyty podzespół", "Takie wpisy zostawia sam procesor albo płyta główna.")
		}
		if processor {
			cause(diagnose.Strong, "Niestabilny CPU", "Zły był wynik samych obliczeń.")
			step("Wyłącz w BIOS-ie podkręcenie, PBO i Curve Optimizer albo undervolting, a potem powtórz test.")
		}
		if memory {
			cause(diagnose.Strong, "Niestabilny RAM", "RAM oddał inne dane, niż dostał.")
			cause(diagnose.Possible, "Kontroler pamięci w CPU", "Przy szybkim RAM-ie to on bywa słabszym ogniwem.")
			step("Wyłącz w BIOS-ie XMP albo EXPO i powtórz test.", "Potem testuj po jednej kości, żeby znaleźć winną.")
		} else if processor {
			cause(diagnose.Possible, "Niestabilny RAM", "Złe dane z RAM-u też potrafią zepsuć obliczenia.")
			step("Wyłącz XMP albo EXPO, jeśli powrót CPU do zwykłych ustawień nie pomoże.")
		}
		if graphics {
			cause(diagnose.Strong, "Niestabilna karta graficzna", "Błąd wyszedł w trakcie obciążania GPU.")
			cause(diagnose.Possible, "Sterownik GPU", "Reset karty potrafi wywołać też sam sterownik.")
			step("Zdejmij podkręcenie GPU, także fabryczne „OC mode” w programie producenta.", "Zainstaluj sterownik GPU od nowa.")
		}
		if says("nagle się zakończył") {
			cause(diagnose.Possible, "Niestabilny CPU albo RAM", "Proces z obciążeniem skończył się bez powodu, a robi tylko proste obliczenia.")
			step("Powtórz test. Jeśli to się powtarza, wyłącz XMP i podkręcenie.")
		}
		power()
		if len(verdict.Steps) == 0 {
			step("Wyłącz XMP i podkręcenie, a potem powtórz test.")
		}
		step("Zrób kopię ważnych plików, zanim komputer znów będzie stabilny.")
		verdict.Unknown = "Test pokazuje, że coś się myli, ale nie zawsze która część. Pewność daje dopiero powtórka po zmianie jednej rzeczy."
	case Crashed:
		verdict.Title = fmt.Sprintf("Komputer nie przetrwał testu, etap „%s”", r.Where())
		verdict.Text = fmt.Sprintf("Ostatni znak życia był %s po starcie etapu, a potem komputer uruchomił się od nowa.", spell(r.Pulse.Sub(r.PhaseAt)))
		switch r.phase().ID {
		case "ram":
			cause(diagnose.Strong, "RAM albo XMP", "Komputer padł, gdy pracował głównie RAM.")
		case "cpu-all":
			cause(diagnose.Possible, "Chłodzenie, zasilacz albo podkręcenie CPU", "Ten etap bierze najwięcej prądu i najmocniej grzeje CPU.")
		case "cpu-each":
			cause(diagnose.Possible, "Za niskie napięcie CPU przy najwyższych zegarach", "Tak objawia się za mocny Curve Optimizer albo undervolting.")
		case "gpu":
			cause(diagnose.Strong, "Karta graficzna, jej sterownik albo zasilacz", "Komputer padł, gdy pracowało głównie GPU.")
		default:
			cause(diagnose.Possible, "Zasilacz", "Komputer padł dopiero wtedy, gdy wszystko pracowało naraz.")
		}
		if r.MaxCPU >= hotCPU {
			cause(diagnose.Possible, "Przegrzanie CPU", fmt.Sprintf("Przed końcem było %.0f°C.", r.MaxCPU))
		}
		power()
		step("Zajrzyj do Issues: przy Blue Screenie będzie tam kod błędu, a przy zaniku zasilania samo nagłe wyłączenie.",
			"Wyłącz w BIOS-ie XMP i podkręcenie, a potem powtórz ten sam test.", "Jeśli padnie znowu, testuj po jednej części, żeby zawęzić winnego.")
		verdict.Unknown = "Jeśli w tym czasie ktoś sam zrestartował komputer albo zabrakło prądu, ten wynik nic nie znaczy."
	case Hot:
		verdict.Title = "Test przerwany, bo zrobiło się za gorąco"
		verdict.Text = fmt.Sprintf("Blackbox przerywa od %d°C na CPU i %d°C na GPU.", cpuLimit, gpuLimit)
		cause(diagnose.Strong, "Za słabe chłodzenie", "Temperatura rosła aż do granicy, choć sprzęt zwykle sam wtedy zwalnia.")
		step("Sprawdź, czy wentylatory się kręcą, i wyczyść kurz.", "Jeśli chłodzenie CPU ma kilka lat, wymień pastę termoprzewodzącą.",
			"W laptopie ustaw go na twardej powierzchni. Tam wysokie temperatury pod pełnym obciążeniem są częste.")
		if len(r.Faults) > 0 {
			verdict.Text += " Przedtem test znalazł też błędy."
		}
	case Interrupted:
		verdict.Title, verdict.Text = "Test się urwał", "Blackbox został zamknięty w trakcie, więc o stabilności nic z tego nie wynika."
		step("Uruchom test jeszcze raz i zostaw Blackboxa włączonego.")
	case Empty:
		verdict.Title, verdict.Text = "Test niczego nie sprawdził", "Wszystkie etapy zostały pominięte, więc o stabilności nic nie wiadomo. Powód jest niżej."
	default:
		verdict.Title, verdict.Text = "Test przerwany", "O stabilności nic pewnego z tego nie wynika."
		if done := r.checked(); len(done) > 0 {
			verdict.Text = "Bez błędów skończyły się etapy: " + strings.Join(done, ", ") + "."
		}
	}
	return verdict
}

func (r Result) title(id string) string {
	for _, phase := range r.Phases {
		if phase.ID == id {
			return phase.Title
		}
	}
	return id
}

func decimal(value float64, digits int) string {
	return strings.ReplaceAll(strconv.FormatFloat(value, 'f', digits, 64), ".", ",")
}

// thousands rozdziela tysiące twardą spacją.
func thousands(value int64) string {
	text := strconv.FormatInt(value, 10)
	for at := len(text) - 3; at > 0; at -= 3 {
		text = text[:at] + "\u00a0" + text[at:]
	}
	return text
}

func spell(length time.Duration) string {
	seconds := max(0, int(length.Seconds()))
	if seconds < 60 {
		return fmt.Sprintf("%d s", seconds)
	}
	return fmt.Sprintf("%d min %d s", seconds/60, seconds%60)
}

// Bad mówi, czy wynik świadczy o niestabilności.
func (r Result) Bad() bool { return r.Outcome == Failed || r.Outcome == Crashed }
