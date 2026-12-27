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

// incident to materiał do jednego wyjaśnienia: najnowsze wystąpienie i to, co wiadomo o wcześniejszych.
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

func init() { // osobno, bo reguły korzystają z tej samej mapy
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
	often        = 3                  // tyle powtórek zmienia przypadek w prawidłowość
	busy         = 800                // promile
	fullMemory   = 940                // promile
	hot          = 85                 // stopnie karty graficznej
	choking      = 500                // milisekundy spóźnienia pomiaru
	freshReading = 5 * time.Minute    // starszy pomiar nie opisuje już chwili awarii
	recently     = 3 * 24 * time.Hour // zmiana starsza niż to raczej nie jest iskrą
	copyFirst    = "Najpierw skopiuj ważne pliki na inny dysk albo do chmury. Dopiero potem sprawdzaj i naprawiaj."
	coincidence  = "Zbieg w czasie to poszlaka, a nie dowód."
)

func (i incident) counted(issue *Issue) {
	if i.count > 1 {
		issue.Facts = append(issue.Facts, fmt.Sprintf("Zapisano to %s, pierwszy raz %s, ostatni %s.", times(i.count), moment(i.first), moment(i.last.Time)))
	} else {
		issue.Facts = append(issue.Facts, fmt.Sprintf("Zapisano to raz, %s.", moment(i.last.Time)))
	}
}

// window mówi, które pomiary mogą opisywać zdarzenie. Nagłe wyłączenie system zapisuje dopiero
// po ponownym włączeniu, więc liczy się czas między dwoma ostatnimi startami.
func (i incident) window() (earliest, at time.Time) {
	at = i.last.Time
	if i.last.Type != events.PowerLoss && i.last.Type != events.BlueScreen {
		return at.Add(-freshReading), at
	}
	for _, event := range slices.Backward(i.Events) {
		if event.Type != events.Started || event.Time.After(i.last.Time) {
			continue
		}
		if at.Equal(i.last.Time) && i.last.Time.Sub(event.Time) < sameCrash {
			at = event.Time // start po wyłączeniu, wszystko późniejsze to już nowa praca
			continue
		}
		return event.Time, at
	}
	return at.Add(-24 * time.Hour), at
}

// beside szuka innego wpisu z tej samej chwili. Dwa ślady jednego zdarzenia znaczą więcej niż każdy osobno.
func (i incident) beside(kinds ...events.Type) (events.Event, bool) {
	for _, event := range slices.Backward(i.Events) {
		if slices.Contains(kinds, event.Type) && event.Time.Sub(i.last.Time).Abs() < sameCrash {
			return event, true
		}
	}
	return events.Event{}, false
}

// blamesHardware dopisuje błąd sprzętu zapisany razem z wyłączeniem.
func (i incident) blamesHardware(issue *Issue) bool {
	found, known := i.beside(events.HardwareError)
	if known {
		issue.Facts = append(issue.Facts, "Prawie w tej samej chwili, "+moment(found.Time)+", system zapisał też poważny błąd sprzętu.")
		issue.Causes = append(issue.Causes, Cause{"Hardware: CPU, RAM, płyta główna albo zasilacz", Strong,
			"Sprzęt sam zgłosił poważny błąd, a taki błąd potrafi od razu wyłączyć komputer."})
	}
	return known
}

// measured dopisuje, co Blackbox zmierzył tuż przed zdarzeniem.
func (i incident) measured(issue *Issue) (Reading, bool) {
	if i.Before == nil {
		return Reading{}, false
	}
	reading, known := i.Before(i.window())
	if !known {
		issue.Facts = append(issue.Facts, "Blackbox nie nagrywał w tamtej chwili, więc nie ma pomiarów.")
		return reading, false
	}
	parts := []string{"CPU " + share(reading.CPU), "RAM " + share(reading.Mem), "dysk " + share(reading.Disk)}
	if reading.GPU >= 0 {
		card := "GPU " + share(reading.GPU)
		if reading.GPUTemp > 0 {
			card += fmt.Sprintf(" i %d°C", reading.GPUTemp)
		}
		parts = append(parts, card)
	}
	text := "Ostatnia minuta pomiarów: " + strings.Join(parts, ", ") + "."
	if reading.Front != "" {
		text += " Na ekranie: " + plain(reading.Front) + "."
	}
	issue.Facts = append(issue.Facts, text)
	i.sensed(issue, reading.Sensors)
	return reading, true
}

// sensed dopisuje czujniki z ostatniej minuty. Napięcie poza normą to poszlaka, bo czujniki płyt bywają źle wyskalowane.
func (i incident) sensed(issue *Issue, readings []sensors.Reading) {
	var parts []string
	if hottest, known := sensors.Hottest(readings, sensors.CPU); known {
		parts = append(parts, "CPU "+decimal(hottest.Value)+"°C")
		if hottest.Value >= hottest.Limit() {
			issue.Causes = append(issue.Causes, Cause{"Przegrzanie CPU", Possible, "Chwilę wcześniej CPU miał " + decimal(hottest.Value) + "°C."})
		}
	}
	for _, reading := range readings {
		least, most, rail := reading.Rail()
		if !rail {
			continue
		}
		parts = append(parts, "linia +12V "+volts(reading.Value))
		if reading.Value < least || reading.Value > most {
			issue.Causes = append(issue.Causes, Cause{"Zasilacz", Possible,
				"Linia 12 V miała " + volts(reading.Value) + ", a norma to od " + volts(least) + " do " + volts(most) + ". Czujniki płyt bywają niedokładne, więc sprawdź miernikiem albo w BIOS-ie."})
		}
	}
	if len(parts) > 0 {
		issue.Facts = append(issue.Facts, "Czujniki tuż przed: "+strings.Join(parts, ", ")+".")
	}
}

// changed szuka zmian z ostatnich dni przed pierwszym wystąpieniem. Późniejsza zmiana nie mogła być przyczyną.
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
		Why: "Krótko przed pierwszym razem zmieniło się: " + strings.Join(found, "; ") + ". " + coincidence,
	})
}

// Sterowniki, jądro i duże aktualizacje systemu. Codzienne definicje Defendera celowo tu nie pasują.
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

// memoryTest i kolejne kroki zależą od systemu, bo narzędzia są inne.
func (i incident) memoryTest() string {
	if i.Windows {
		return "Zrób test RAM-u: w menu Start wpisz „Diagnostyka pamięci systemu Windows”. Komputer uruchomi się ponownie, a test nie rusza plików."
	}
	return "Zrób test RAM-u programem MemTest86+ z pendrive'a. Test nie rusza plików."
}

func (i incident) diskTest() string {
	if i.Windows {
		return "Zobacz stan dysków w Hardware, Disks. Jeśli któryś milczy, przeczyta go Deep scan. To tylko odczyt, niczego nie zmienia."
	}
	return "Sprawdź kondycję dysku komendą „sudo smartctl -a /dev/NAZWA” z pakietu smartmontools. To tylko odczyt, niczego nie zmienia."
}

func (i incident) graphicsDriver() string {
	if i.Windows {
		return "Zainstaluj aktualny sterownik GPU ze strony producenta. Jeśli kłopot zaczął się po aktualizacji, wróć do poprzedniego: Menedżer urządzeń, GPU, Właściwości, Sterownik, „Przywróć sterownik”."
	}
	return "Zaktualizuj system razem ze sterownikiem GPU. Jeśli kłopot zaczął się po aktualizacji, uruchom poprzedni kernel z menu startowego."
}

func powerLoss(issue *Issue, i incident) {
	issue.Title = "Nagłe wyłączenie komputera"
	issue.Meaning = "System przestał działać nagle, zamiast zamknąć się po kolei. Zauważył to dopiero przy następnym starcie, więc godzina wpisu to chwila ponownego włączenia."
	i.counted(issue)
	hardwareFailed := i.blamesHardware(issue)
	held := i.last.Field("LongPowerButtonPressDetected") == "true" || !slices.Contains([]string{"", "0"}, i.last.Field("PowerButtonTimestamp"))
	if held {
		issue.Facts = append(issue.Facts, "System zapisał użycie przycisku zasilania.")
	}
	if state := i.last.Field("SleepInProgress"); state != "" && state != "0" && state != "false" {
		issue.Facts = append(issue.Facts, "Komputer był wtedy w trakcie usypiania albo wybudzania.")
		issue.Causes = append(issue.Causes, Cause{"Kłopot z usypianiem", Possible, "Wyłączenie wypadło w trakcie usypiania albo wybudzania."})
	}
	reading, known := i.measured(issue)
	if known {
		issue.Facts = append(issue.Facts, "Ostatni pomiar jest z "+moment(reading.Last)+". Potem nagranie się urywa.")
	}
	frozen := Cause{"Zawieszenie i wyłączenie przyciskiem", Weak, "Tak samo wygląda w dzienniku, ale nic konkretnego na to nie wskazuje."}
	switch {
	case held:
		frozen.Strength, frozen.Why = Strong, "System zapisał przycisk zasilania, a zwykle przytrzymuje się go wtedy, gdy komputer nie reaguje."
	case known && reading.Lag >= choking:
		frozen.Strength, frozen.Why = Possible, "Tuż przed końcem nagrania komputer reagował z opóźnieniem."
	}
	issue.Causes = append(issue.Causes, frozen,
		Cause{"Zanik prądu albo odłączony kabel", Possible, "To najzwyklejsze wyjaśnienie pojedynczego wyłączenia. Dziennik nie potrafi go potwierdzić ani wykluczyć."})
	if hardwareFailed {
		issue.Weight = Serious
		issue.Causes[len(issue.Causes)-1] = Cause{"Zanik prądu albo odłączony kabel", Weak, "Sam zanik prądu zwykle nie zostawia wpisu o błędzie sprzętu."}
	}
	heat := Cause{"Zasilacz albo przegrzanie", Weak, "Nie widać na to śladów, ale takie wyłączenia nie zostawiają wpisu o przyczynie."}
	loaded := known && (reading.CPU >= busy || reading.GPU >= busy)
	switch {
	case known && reading.GPUTemp >= hot:
		heat.Strength, heat.Why = Possible, fmt.Sprintf("GPU miał chwilę wcześniej %d°C.", reading.GPUTemp)
	case loaded && i.count >= often:
		heat.Strength, heat.Why = Possible, "Komputer był mocno obciążony, a takie wyłączenia się powtarzają."
	case loaded:
		heat.Why = "Komputer był wtedy mocno obciążony, ale to za mało, żeby coś przesądzać."
	}
	issue.Causes = append(issue.Causes, heat)
	issue.Steps = []string{
		"Przypomnij sobie tamtą chwilę: czy zgasło światło, czy komputer zamarł i przytrzymano przycisk. To rozstrzyga najwięcej.",
		"Jeśli zdarza się to pod obciążeniem, sprawdź, czy wentylatory się kręcą i czy w środku nie ma kurzu.",
		"Sprawdź kabel zasilający i listwę. Jeśli wyłączenia wracają, warto podmienić zasilacz na próbę.",
	}
	issue.Unknown = "Po nagłym wyłączeniu system nie zdąża zapisać powodu, więc przyczyny nie da się tu ustalić na pewno."
	if i.count >= often {
		issue.Weight = Serious
	}
}

func blueScreen(issue *Issue, i incident) {
	known, found := stopCodes[i.last.Code]
	issue.Title = "Blue Screen, stop code " + i.last.Code
	issue.Meaning = "Windows trafił na błąd, przy którym dalsza praca groziła uszkodzeniem danych, więc zatrzymał się celowo."
	i.counted(issue)
	if found {
		issue.Title = "Blue Screen: " + known.name
		issue.Meaning += " " + known.meaning
		issue.Facts = append(issue.Facts, fmt.Sprintf("Stop code to %s, czyli %s.", i.last.Code, known.name))
	} else {
		issue.Facts = append(issue.Facts, "Stop code to "+i.last.Code+". Blackbox nie ma jego opisu.")
	}
	for _, event := range slices.Backward(i.all) {
		if path := event.Field("param2"); path != "" {
			issue.Facts = append(issue.Facts, "Windows zapisał memory dump: "+path+".")
			break
		}
	}
	i.measured(issue)
	i.suspect(issue)
	i.minidump(issue)

	if known.suspect != hardware || !found {
		i.blamesHardware(issue)
	}
	why := "Ten kod zwykle na to wskazuje, ale miewa też inne przyczyny."
	switch {
	case !found:
	case known.suspect == graphics:
		issue.Causes = append(issue.Causes, Cause{"Sterownik GPU albo sam GPU", Strong, "Ten stop code dotyczy wprost GPU."})
		issue.Steps = append(issue.Steps, i.graphicsDriver())
	case known.suspect == memory:
		issue.Causes = append(issue.Causes, Cause{"RAM", Possible, why}, Cause{"Sterownik, który nadpisał cudzą pamięć", Possible, "Daje dokładnie ten sam kod."})
		issue.Steps = append(issue.Steps, i.memoryTest())
	case known.suspect == disk:
		issue.Causes = append(issue.Causes, Cause{"Dysk albo jego połączenie", Possible, why})
		issue.Steps = append(issue.Steps, copyFirst, i.diskTest())
	case known.suspect == hardware:
		issue.Causes = append(issue.Causes, Cause{"Hardware: CPU, RAM, płyta główna albo zasilacz", Strong, "Ten stop code pojawia się, gdy błąd zgłasza sam sprzęt."},
			Cause{"Overclocking albo undervolting", Possible, "Częsty powód tego kodu na komputerach ze zmienionymi ustawieniami."})
		issue.Steps = append(issue.Steps, "Jeśli CPU, RAM albo GPU jest po overclockingu, wróć do ustawień fabrycznych. W RAM-ie dotyczy to też profilu XMP lub EXPO.", i.memoryTest())
	case known.suspect == systemFiles:
		issue.Causes = append(issue.Causes, Cause{"Uszkodzone pliki Windowsa albo dysk", Possible, why})
		issue.Steps = append(issue.Steps, i.diskTest(), "Sprawdź pliki systemu komendą „sfc /scannow” w terminalu otwartym jako administrator. Naprawi uszkodzone pliki Windowsa, Twoich nie rusza.")
	default:
		issue.Causes = append(issue.Causes, Cause{"Sterownik któregoś urządzenia", Possible, why}, Cause{"RAM", Weak, "Wadliwy RAM potrafi dać prawie każdy stop code."})
	}
	i.changed(issue, aboutDrivers, "Niedawna aktualizacja albo nowy sterownik")
	issue.Steps = append(issue.Steps,
		"Odłącz sprzęt dodany w ostatnich dniach i zobacz, czy kłopot wróci.",
		"Zainstaluj zaległe aktualizacje Windowsa i sterowników.")
	issue.Unknown = "Kod mówi, na czym system się zatrzymał, a nie kto zawinił. Sterownik potrafi wskazać minidump. Blackbox przeczyta go podczas Deep scan, a dokładniej zrobi to WinDbg od Microsoftu."
}

// minidump dokłada to, co z pliku zrzutu odczytał Deep scan.
// Składniki Windowsa, które wywracają się na złych danych od kogoś innego. Same rzadko są winne.
var windowsOwn = regexp.MustCompile(`(?i)^(ntoskrnl|ntkrnl.*|hal|win32k.*|ntfs|fltmgr|tcpip|ndis|dxgkrnl|dxgmms\d*|storport|stornvme|storahci|volsnap|disk|classpnp|wdf01000|ci|cng|clfs)\.(sys|exe|dll)$`)

// suspect dopisuje sterownik, który Windows sam powiązał z tym Blue Screen.
func (i incident) suspect(issue *Issue) {
	found, known := i.beside(events.Suspect)
	if !known {
		return
	}
	driver := found.Module
	issue.Facts = append(issue.Facts, "Windows sam wskazał prawdopodobnie powiązany sterownik: "+driver+".")
	switch {
	case strings.EqualFold(driver, "ntfs.sys"):
		issue.Causes = append(issue.Causes, Cause{"Dysk, RAM albo sterownik, który zepsuł dane", Possible,
			"Ntfs.sys to część Windowsa od plików na dysku. Zwykle sam jest sprawny, a wywraca się na złych danych."})
		issue.Steps = append(issue.Steps, i.diskTest(), i.memoryTest())
	case windowsOwn.MatchString(driver):
		issue.Facts = append(issue.Facts, driver+" należy do samego Windowsa, więc to nie wskazuje winnego.")
	default:
		issue.Causes = append(issue.Causes, Cause{"Sterownik " + driver, Strong, "Windows sam go wskazał. To podejrzenie systemu, a nie wyrok."})
		issue.Steps = append(issue.Steps, "Sprawdź w sieci, do czego należy "+driver+", i zaktualizuj albo odinstaluj ten program lub sterownik.")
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
			issue.Facts = append(issue.Facts, "Deep scan przeczytał "+dump.File+", ale plik nie wskazuje sterownika.")
		case dump.Kernel:
			issue.Facts = append(issue.Facts, "Według "+dump.File+" błąd wystąpił w "+dump.Module+", czyli w samym Windowsie. To nie wskazuje winnego.")
		default:
			issue.Facts = append(issue.Facts, "Według "+dump.File+" błąd wystąpił w "+dump.Module+".")
			issue.Causes = append(issue.Causes, Cause{"Sterownik " + dump.Module, Strong, "Adres błędu leży w tym pliku. Mógł jednak dostać złe dane od czegoś innego."})
			issue.Steps = append(issue.Steps, "Sprawdź w sieci, do czego należy "+dump.Module+", i zaktualizuj albo odinstaluj ten program lub sterownik.")
		}
		return
	}
}

func appCrash(issue *Issue, i incident) {
	name := plain(i.last.Program)
	issue.Title = "Crash: " + name
	issue.Meaning = "Program trafił na błąd, z którym sobie nie poradził, i system go zamknął. Reszta komputera działała dalej."
	i.counted(issue)
	if meaning := exceptions[i.last.Code]; meaning != "" {
		issue.Facts = append(issue.Facts, fmt.Sprintf("Kod błędu to %s: %s.", i.last.Code, meaning))
	} else if i.last.Code != "" && i.last.Code != "0x0" {
		issue.Facts = append(issue.Facts, "Kod błędu to "+i.last.Code+". Blackbox nie ma jego opisu.")
	}
	module := i.last.Module
	same := 0
	for _, event := range i.all {
		if strings.EqualFold(event.Module, module) {
			same++
		}
	}
	if module != "" {
		text := "Błąd wystąpił w pliku " + module
		if len(i.all) > 1 {
			text += fmt.Sprintf(" (%d z %d przypadków)", same, len(i.all))
		}
		issue.Facts = append(issue.Facts, text+".")
	}
	reading, known := i.measured(issue)

	if known && reading.Mem >= fullMemory {
		issue.Causes = append(issue.Causes, Cause{"Zabrakło RAM-u", Possible, "Tuż przed crashem RAM był zajęty w " + share(reading.Mem) + "."})
		issue.Steps = append(issue.Steps, "Zamknij inne programy, zwłaszcza przeglądarkę, i sprawdź, czy crash wróci.")
	}
	lower := strings.ToLower(module)
	switch {
	case graphicsModule(module):
		strength := Possible
		if same >= often {
			strength = Strong
		}
		issue.Causes = append(issue.Causes, Cause{"Sterownik GPU", strength, "Crash nastąpił w pliku, który należy do sterownika GPU. Mógł też sam podać mu złe dane."})
		issue.Steps = append(issue.Steps, i.graphicsDriver())
	case strings.EqualFold(module, i.last.Program):
		issue.Causes = append(issue.Causes, Cause{"Błąd w samym programie", Possible, "Crash nastąpił w jego własnym pliku, a nie w cudzym."})
	case lower != "" && !slices.Contains(systemModules, lower):
		issue.Causes = append(issue.Causes, Cause{"Plugin albo biblioteka " + module, Possible, "Błąd wystąpił w tym pliku, choć mógł tylko odebrać złe dane od programu."})
	}
	if i.last.Code == "0xc0000006" {
		issue.Causes = append(issue.Causes, Cause{"Dysk", Possible, "Ten kod oznacza, że nie udało się odczytać z dysku części programu."})
		issue.Steps = append(issue.Steps, i.diskTest())
	}
	i.changed(issue, func(change Change) bool {
		return aboutProgram(i.last.Program)(change) || graphicsModule(module) && aboutDrivers(change)
	}, "Niedawna zmiana w systemie")
	if len(issue.Causes) == 0 {
		issue.Causes = append(issue.Causes, Cause{"Błąd programu albo jego uszkodzone pliki", Weak, "To najczęstszy powód, ale wpis nie wskazuje niczego konkretnego."})
	}
	issue.Steps = append(issue.Steps,
		"Zaktualizuj program. W grach ze Steama użyj też „Sprawdź spójność plików gry”.",
		"Wyłącz pluginy, overlaye i mody, a potem włączaj je po jednym.")
	if i.count >= often {
		issue.Steps = append(issue.Steps, "Crash się powtarza, więc warto zgłosić go autorom. „Przygotuj raport” zbierze potrzebne szczegóły.")
	}
	issue.Unknown = "Wpis mówi, w którym miejscu był crash. Powód mógł powstać wcześniej i w innym miejscu."
}

func appHang(issue *Issue, i incident) {
	issue.Title = plain(i.last.Program) + " przestał odpowiadać"
	issue.Meaning = "Okno programu przestało reagować na dłużej i zostało zamknięte. To nie musi być crash, bo program mógł na coś czekać."
	i.counted(issue)
	reading, known := i.measured(issue)
	if known && reading.Disk >= busy {
		issue.Causes = append(issue.Causes, Cause{"Zajęty dysk", Possible, "Tuż wcześniej dysk pracował na " + share(reading.Disk) + "."})
	}
	if known && reading.Mem >= fullMemory {
		issue.Causes = append(issue.Causes, Cause{"Zabrakło RAM-u", Possible, "Tuż wcześniej RAM był zajęty w " + share(reading.Mem) + "."})
	}
	if known && reading.CPU >= busy {
		issue.Causes = append(issue.Causes, Cause{"Zajęty CPU", Possible, "Tuż wcześniej CPU pracował na " + share(reading.CPU) + "."})
	}
	i.changed(issue, aboutProgram(i.last.Program), "Niedawna aktualizacja programu")
	if len(issue.Causes) == 0 {
		issue.Causes = append(issue.Causes, Cause{"Program czekał na coś albo miał błąd", Weak, "Nic w pomiarach ani zmianach nie tłumaczy zawieszenia."})
	}
	issue.Steps = []string{
		"Następnym razem poczekaj minutę przed zamknięciem. Przy dużych plikach program często wraca sam.",
		"Zaktualizuj program i na próbę wyłącz jego pluginy.",
		"Obejrzyj tamtą chwilę na Timeline: widać, co jeszcze wtedy pracowało.",
	}
	issue.Unknown = "System zapisuje, że program nie odpowiadał, ale nie zapisuje, na co czekał."
}

func outOfMemory(issue *Issue, i incident) {
	issue.Title = "Zabrakło RAM-u, system zamknął " + i.last.Program
	issue.Meaning = "Skończył się RAM i system zamknął program, żeby cały komputer się nie zatrzymał."
	i.counted(issue)
	i.measured(issue)
	issue.Causes = []Cause{
		{"Za dużo otwartych naraz programów", Possible, "System wybiera zwykle program, który zajmuje najwięcej, a niekoniecznie ten, który zawinił."},
		{"Memory leak w którymś programie", Possible, "Widać to na Timeline, jeśli zajęty RAM rósł powoli przez dłuższy czas."},
	}
	issue.Steps = []string{"Obejrzyj tamtą chwilę na Timeline i sprawdź, co zajmowało najwięcej RAM-u.", "Zamykaj programy, których nie używasz. Jeśli to wraca, pomoże większy plik wymiany albo dołożenie RAM-u."}
	issue.Unknown = "Wpis wskazuje zamknięty program, a nie ten, przez który RAM się skończył."
}

func serviceCrash(issue *Issue, i incident) {
	issue.Title = "Crash usługi: " + i.last.Program
	issue.Meaning = "Program pracujący w tle zakończył się niespodziewanie. Windows zwykle uruchamia go od nowa i nic nie widać."
	i.counted(issue)
	i.changed(issue, aboutProgram(i.last.Program), "Niedawna aktualizacja")
	if len(issue.Causes) == 0 {
		issue.Causes = []Cause{{"Błąd programu, do którego należy usługa", Weak, "Wpis nie podaje żadnego powodu."}}
	}
	issue.Steps = []string{"Jeśli wszystko działa, nic nie rób. Pojedyncze przypadki są normalne.", "Jeśli to wraca, zaktualizuj albo zainstaluj ponownie program, do którego należy ta usługa."}
	issue.Unknown = "System zapisał tylko to, że usługa się skończyła."
}

func graphicsReset(issue *Issue, i incident) {
	issue.Title = "Reset sterownika GPU"
	issue.Meaning = "GPU nie odpowiedział na czas i system uruchomił jego sterownik od nowa (TDR). Zwykle widać wtedy czarny ekran na sekundę albo gra kończy się crashem."
	if strings.Contains(i.last.Detail, "Xid") { // sterownik NVIDIA na Linuksie zapisuje tak różne błędy, także niegroźne
		issue.Title = "Błąd sterownika NVIDIA (Xid)"
		issue.Meaning = "Sterownik zapisał błąd GPU. Numer po słowie Xid mówi jaki, a jego opis jest w dokumentacji NVIDII."
	}
	i.counted(issue)
	reading, known := i.measured(issue)
	issue.Causes = append(issue.Causes, Cause{"Sterownik GPU", Possible, "To najczęstszy powód takiego wpisu."})
	unstable := Cause{"Overclocking, zasilanie albo zużyty GPU", Weak, "Nic na to wprost nie wskazuje."}
	if i.count >= often {
		unstable.Strength, unstable.Why = Possible, "Kłopot się powtarza."
	}
	issue.Causes = append(issue.Causes, unstable)
	if known && reading.GPUTemp >= hot {
		issue.Causes = append(issue.Causes, Cause{"Przegrzanie GPU", Possible, fmt.Sprintf("Chwilę wcześniej GPU miał %d°C.", reading.GPUTemp)})
	}
	i.changed(issue, aboutDrivers, "Niedawna zmiana sterownika")
	issue.Steps = []string{i.graphicsDriver(), "Jeśli GPU jest po overclockingu, przywróć ustawienia fabryczne.", "Sprawdź, czy wentylatory GPU się kręcą i czy nie ma w nich kurzu."}
	issue.Unknown = "Ten sam wpis powstaje przy błędzie gry, sterownika i samego GPU."
}

func diskBad(issue *Issue, i incident) {
	issue.Title = "Bad sector na dysku"
	issue.Meaning = "Dysk nie zdołał odczytać albo zapisać fragmentu danych. Może to być pojedyncze miejsce, ale też początek końca dysku."
	i.counted(issue)
	issue.device(i)
	issue.Causes = []Cause{{"Zużyty albo uszkodzony dysk", Strong, "Wpis pochodzi od samego dysku."}}
	issue.Steps = []string{copyFirst, i.diskTest(), "Jeśli program pokaże zły stan albo wpisy wracają, wymień dysk."}
	issue.Unknown = "Nie wiadomo, które pliki leżą w tym miejscu, ani jak szybko będzie się pogarszać."
}

func diskErrors(issue *Issue, i incident) {
	issue.Title = "Timeout dysku"
	issue.Meaning = "System poprosił dysk o dane i nie dostał ich na czas albo dostał błąd. Komputer mógł wtedy złapać krótki freeze."
	i.counted(issue)
	issue.device(i)
	i.measured(issue)
	aging := Cause{"Dysk się zużywa", Possible, "Tak często zaczynają się kłopoty z dyskiem, ale pojedynczy wpis niczego nie przesądza."}
	if i.count >= often {
		aging.Why = "Wpis się powtarza."
		issue.Weight = Serious
	}
	issue.Causes = []Cause{aging,
		{"Kabel, przejściówka albo port", Possible, "Daje takie same wpisy, zwłaszcza przy dyskach zewnętrznych i SATA."},
		{"Odłączony pendrive albo dysk przenośny", Weak, "Wyjęcie go w trakcie pracy zostawia podobny ślad."}}
	issue.Steps = []string{copyFirst, i.diskTest(), "Dociśnij albo wymień kabel dysku, a dysk przenośny podłącz do innego portu."}
	issue.Unknown = "Wpis podaje urządzenie, ale nie mówi, czy zawinił dysk, czy połączenie."
}

func filesDamaged(issue *Issue, i incident) {
	issue.Title = "Uszkodzony system plików"
	issue.Meaning = "Spis plików na dysku jest w jakimś miejscu niespójny. Część plików może się nie otwierać."
	i.counted(issue)
	issue.device(i)
	issue.Causes = []Cause{
		{"Nagłe wyłączenie komputera w trakcie zapisu", Possible, "To najczęstszy powód. Sprawdź, czy na liście jest też nagłe wyłączenie z tego czasu."},
		{"Uszkodzony dysk", Possible, "Wpis nie pozwala tego wykluczyć."}}
	issue.Steps = []string{copyFirst, i.diskTest()}
	if i.Windows {
		issue.Steps = append(issue.Steps, "Potem sprawdź dysk: Eksplorator, prawy przycisk na dysku, Właściwości, Narzędzia, Sprawdź. Naprawa zmienia dane na dysku, dlatego najpierw kopia.")
	} else {
		issue.Steps = append(issue.Steps, "Potem sprawdź system plików z pendrive'a z Linuksem. Naprawa zmienia dane na dysku, dlatego najpierw kopia.")
	}
	issue.Unknown = "Nie wiadomo, których plików to dotyczy."
}

func hardwareError(issue *Issue, i incident) {
	issue.Title = "Błąd sprzętu (WHEA)"
	issue.Meaning = "CPU, RAM albo płyta główna same powiadomiły system o błędzie, którego nie dało się naprawić."
	i.counted(issue)
	if other, known := i.beside(events.PowerLoss, events.BlueScreen); known {
		issue.Facts = append(issue.Facts, "Prawie w tej samej chwili, "+moment(other.Time)+", system zapisał: "+strings.ToLower(other.Title)+".")
	}
	i.measured(issue)
	issue.Causes = []Cause{
		{"Overclocking albo undervolting", Possible, "To częsty powód na komputerach ze zmienionymi ustawieniami CPU lub RAM-u."},
		{"Uszkodzony podzespół albo zasilacz", Possible, "Wpis pochodzi wprost od sprzętu."}}
	issue.Steps = []string{"Przywróć w BIOS-ie ustawienia fabryczne CPU i RAM-u, wyłącz też profil XMP lub EXPO.", i.memoryTest(), "Sprawdź temperatury i czy wentylatory się kręcą."}
	issue.Unknown = "Które urządzenie zgłosiło błąd, widać czasem w danych technicznych, ale ich odczytanie wymaga wprawy."
}

func hardwareFixed(issue *Issue, i incident) {
	issue.Title = "Skorygowany błąd sprzętu (WHEA)"
	issue.Meaning = "Przy przesyłaniu danych wewnątrz komputera zdarzył się błąd i sprzęt od razu go poprawił. Nic nie zginęło."
	i.counted(issue)
	issue.Causes = []Cause{{"Oszczędzanie energii na złączu PCI Express", Possible, "Najczęściej takie wpisy pochodzą stamtąd i niczym nie grożą."}, {"Luźno osadzona karta albo dysk M.2", Weak, "Warto sprawdzić, dopiero gdy wpisów są setki."}}
	issue.Steps = []string{"Jeśli komputer działa dobrze, nic nie rób.", "Jeśli wpisów jest bardzo dużo, zaktualizuj BIOS płyty i sprawdź, czy karty są dobrze osadzone."}
	issue.Unknown = "Wpis sam w sobie nie oznacza, że coś się psuje."
}

func updateFailed(issue *Issue, i incident) {
	issue.Title = "Nieudana aktualizacja"
	if name := i.last.Program; name != "" {
		issue.Title += ": " + name
	}
	issue.Meaning = "Windows próbował coś zainstalować i mu się nie udało. System działa dalej w poprzedniej wersji i zwykle sam spróbuje ponownie."
	i.counted(issue)
	if i.last.Code != "" && i.last.Code != "0x0" {
		issue.Facts = append(issue.Facts, "Kod błędu to "+i.last.Code+".")
	}
	for _, change := range i.Changes {
		if change.Time.After(i.last.Time) && change.Detail != "" && change.Detail == i.last.Detail {
			issue.Facts = append(issue.Facts, "Ta sama aktualizacja zainstalowała się później, "+moment(change.Time)+".")
			issue.Steps = []string{"Nic nie trzeba robić, sprawa sama się rozwiązała."}
			break
		}
	}
	issue.Causes = []Cause{{"Przerwane pobieranie albo restart w trakcie", Possible, "Najczęściej kończy się na jednym nieudanym podejściu."}, {"Za mało miejsca na dysku systemowym", Weak, "Wolne miejsce widać w Overview."}}
	if len(issue.Steps) == 0 {
		issue.Steps = []string{"Uruchom komputer ponownie i sprawdź aktualizacje w Ustawieniach, w Windows Update.", "Jeśli błąd wraca, wyszukaj jego kod na stronie pomocy Microsoftu."}
	}
	issue.Unknown = "Sam kod rzadko mówi zwykłym językiem, co poszło nie tak."
}

func (issue *Issue) device(i incident) {
	if i.last.Detail != "" {
		issue.Facts = append(issue.Facts, "Urządzenie według systemu: "+i.last.Detail+".")
	}
}

// diskHealth zgłasza dyski, które same mówią, że coś jest nie tak.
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
			Title: "SMART ostrzega: " + disk.Name, Meaning: "Dysk prowadzi własną statystykę SMART i to ona zgłasza kłopot.",
			Times: []int64{report.Time.UnixMilli()}, Until: report.Time.UnixMilli(),
			Causes:  []Cause{{"Zużyty albo uszkodzony dysk", Strong, "Ostrzeżenie pochodzi od samego dysku."}},
			Steps:   []string{copyFirst, "Zaplanuj wymianę dysku. Do tego czasu nie trzymaj na nim jedynej kopii niczego ważnego."},
			Unknown: "SMART nie mówi, kiedy dysk padnie. Czasem działa jeszcze długo, a czasem kilka dni.",
		}
		issue.Facts = append(issue.Facts, "Odczyt z Deep scan, "+moment(report.Time)+". Status: "+disk.Status+".")
		if disk.Wear != nil {
			issue.Facts = append(issue.Facts, fmt.Sprintf("Zużycie: %d%%.", *disk.Wear))
		}
		if disk.Errors != nil {
			issue.Facts = append(issue.Facts, fmt.Sprintf("Błędy, których dysk nie naprawił: %d.", *disk.Errors))
		}
		issues = append(issues, issue.complete())
	}
	return issues
}
