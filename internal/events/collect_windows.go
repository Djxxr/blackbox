package events

import (
	"bytes"
	"cmp"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"syscall"
	"time"

	"blackbox/internal/problem"
	"blackbox/internal/run"
	"blackbox/internal/winreg"
)

// Zapytania do Podglądu zdarzeń. Numery nic nie znaczą bez źródła, bo różne programy używają tych samych.
var queries = map[string]string{
	"System": `Provider[@Name='Microsoft-Windows-Kernel-Power'] and EventID=41
		or Provider[@Name='Microsoft-Windows-WER-SystemErrorReporting'] and (EventID=1001 or EventID=1019)
		or Provider[@Name='Microsoft-Windows-Kernel-General'] and EventID=12
		or Provider[@Name='Microsoft-Windows-WindowsUpdateClient'] and (EventID=19 or EventID=20)
		or Provider[@Name='Microsoft-Windows-WHEA-Logger'] and (Level=1 or Level=2 or Level=3)
		or Provider[@Name='Display'] and EventID=4101
		or Provider[@Name='disk'] and (EventID=7 or EventID=11 or EventID=51 or EventID=153)
		or Provider[@Name='Ntfs'] and EventID=55
		or Provider[@Name='Service Control Manager'] and (EventID=7045 or EventID=7034 or EventID=7031)`,
	"Application": `Provider[@Name='Application Error'] and EventID=1000
		or Provider[@Name='Application Hang'] and EventID=1002`,
}

const (
	atMost  = "3000"
	warning = 3 // poziom ostrzeżenia w dzienniku Windowsa
)

type entry struct {
	Provider struct {
		Name string `xml:"Name,attr"`
	} `xml:"System>Provider"`
	ID    int `xml:"System>EventID"`
	Level int `xml:"System>Level"`
	Time  struct {
		Value string `xml:"SystemTime,attr"`
	} `xml:"System>TimeCreated"`
	Data []struct {
		Name string `xml:"Name,attr"`
		Text string `xml:",chardata"`
	} `xml:"EventData>Data"`
}

func collect(from time.Time) ([]Event, error) {
	var found []Event
	var failure error
	for log, query := range queries {
		age := time.Since(from).Milliseconds() + 1000
		filter := fmt.Sprintf("*[System[(%s) and TimeCreated[timediff(@SystemTime) <= %d]]]", strings.Join(strings.Fields(query), " "), age)
		output, err := run.Output("wevtutil.exe", "qe", log, "/q:"+filter, "/f:xml", "/rd:true", "/c:"+atMost, "/uni:true")
		if err != nil {
			problem.Log("dziennik "+log, err)
			if len(output) == 0 {
				failure = err
			}
		}
		found = append(found, parse(output)...)
	}
	return append(found, installs()...), failure
}

func parse(output []byte) []Event {
	var found []Event
	decoder := xml.NewDecoder(bytes.NewReader(output)) // wpisy stoją jeden za drugim, bez wspólnego korzenia
	decoder.Strict = false
	for {
		var item entry
		if err := decoder.Decode(&item); err != nil {
			if err != io.EOF && len(found) == 0 {
				return nil
			}
			return found
		}
		at, err := time.Parse(time.RFC3339Nano, item.Time.Value)
		if err != nil {
			continue
		}
		if event, known := describe(item); known {
			event.Time = at
			event.Source = fmt.Sprintf("%s, zdarzenie %d", item.Provider.Name, item.ID)
			event.Raw = item.fields()
			found = append(found, event)
		}
	}
}

// fields zachowuje cały wpis. Wartości bez nazw dostają numery, bo liczy się ich kolejność.
func (e entry) fields() []Field {
	var fields []Field
	for i, data := range e.Data {
		if text := strings.TrimSpace(data.Text); text != "" {
			fields = append(fields, Field{cmp.Or(data.Name, fmt.Sprint(i+1)), text})
		}
	}
	return fields
}

func describe(item entry) (Event, bool) {
	// Starsze programy zapisują wartości bez nazw, wtedy liczy się kolejność.
	value := func(name string, index int) string {
		for _, data := range item.Data {
			if data.Name == name && name != "" {
				return strings.TrimSpace(data.Text)
			}
		}
		if index >= 0 && index < len(item.Data) {
			return strings.TrimSpace(item.Data[index].Text)
		}
		return ""
	}
	switch item.Provider.Name {
	case "Microsoft-Windows-Kernel-Power":
		if code := hexadecimal(value("BugcheckCode", -1)); code != "0x0" {
			return Event{Kind: Power, Type: BlueScreen, Title: "Blue Screen", Detail: "stop code " + code, Code: code}, true
		}
		return Event{Kind: Power, Type: PowerLoss, Title: "Nagłe wyłączenie komputera"}, true
	case "Microsoft-Windows-WER-SystemErrorReporting":
		if item.ID == 1019 {
			driver := value("SuspectedDriver", 0)
			return Event{Kind: Power, Type: Suspect, Title: "Windows wskazał sterownik: " + driver, Module: driver}, driver != ""
		}
		first, _, _ := strings.Cut(value("param1", 0), " ") // 0x00000133 (0x1, 0x1e00, ...)
		code := hexadecimal(first)
		return Event{Kind: Power, Type: BlueScreen, Title: "Blue Screen", Detail: "stop code " + code, Code: code}, true
	case "Microsoft-Windows-Kernel-General":
		return Event{Kind: Boot, Type: Started, Title: "Komputer włączony"}, true
	case "Microsoft-Windows-WindowsUpdateClient":
		if item.ID == 20 {
			return Event{
				Kind: Update, Type: UpdateFailed, Title: "Nieudana aktualizacja",
				Detail: value("updateTitle", 1), Program: value("updateTitle", 1), Code: hexadecimal(value("errorCode", 0)),
			}, true
		}
		return Event{Kind: Update, Type: Updated, Title: "Aktualizacja", Detail: value("updateTitle", 0)}, true
	case "Microsoft-Windows-WHEA-Logger":
		if item.Level == warning {
			return Event{Kind: Hardware, Type: HardwareFixed, Title: "Skorygowany błąd sprzętu (WHEA)"}, true
		}
		return Event{Kind: Hardware, Type: HardwareError, Title: "Błąd sprzętu (WHEA)"}, true
	case "Display":
		return Event{Kind: Hardware, Type: GraphicsReset, Title: "Reset sterownika GPU", Detail: value("", 0)}, true
	case "disk":
		if item.ID == 7 {
			return Event{Kind: Hardware, Type: DiskBad, Title: "Bad sector na dysku", Detail: value("", 0)}, true
		}
		title := map[int]string{11: "Błąd kontrolera dysku", 51: "Błąd dysku przy pamięci wirtualnej", 153: "Timeout dysku"}[item.ID]
		return Event{Kind: Hardware, Type: DiskErrors, Title: title, Detail: value("", 0)}, true
	case "Ntfs", "Microsoft-Windows-Ntfs":
		return Event{Kind: Hardware, Type: FilesDamaged, Title: "Uszkodzony system plików", Detail: value("DriveName", 0)}, true
	case "Service Control Manager":
		if item.ID == 7045 {
			return Event{Kind: Update, Type: ServiceAdded, Title: "Nowa usługa: " + value("ServiceName", 0), Detail: value("ImagePath", 1)}, true
		}
		name := value("param1", 0)
		return Event{Kind: Crash, Type: ServiceCrash, Title: "Crash usługi: " + name, Program: name}, true
	case "Application Error":
		name, module := cmp.Or(value("AppName", 0), "nieznany program"), value("ModuleName", 3)
		return Event{
			Kind: Crash, Type: AppCrash, Title: "Crash: " + name, Detail: module,
			Program: name, Module: module, Code: hexadecimal("0x" + strings.TrimPrefix(value("ExceptionCode", 6), "0x")),
		}, true
	case "Application Hang":
		name := cmp.Or(value("Program", 0), "nieznany program")
		return Event{Kind: Crash, Type: AppHang, Title: "Nie odpowiadał: " + name, Program: name}, true
	}
	return Event{}, false
}

// hexadecimal sprowadza kod do jednej postaci, bo ten sam błąd system podaje raz jako 307, a raz jako 0x00000133.
func hexadecimal(text string) string {
	number, err := strconv.ParseUint(text, 0, 64)
	if err != nil {
		return "0x0"
	}
	return fmt.Sprintf("0x%x", number)
}

// installs podaje ostatnią zmianę wpisu każdego programu, czyli instalację albo aktualizację.
func installs() []Event {
	const path = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`
	var found []Event
	for _, root := range []struct {
		handle syscall.Handle
		view   uint32
	}{{winreg.Machine, winreg.View64}, {winreg.Machine, winreg.View32}, {winreg.User, winreg.View64}} {
		key, err := winreg.Open(root.handle, path, root.view)
		if err != nil {
			continue
		}
		key.Each(root.view, func(_ string, program winreg.Key) {
			hidden, _ := program.Number("SystemComponent")
			if name := program.Text("DisplayName"); name != "" && hidden != 1 {
				found = append(found, Event{
					Time: program.Written(), Kind: Update, Type: Updated, Source: "rejestr, lista programów",
					Title: "Zainstalowany lub zmieniony: " + name, Detail: program.Text("DisplayVersion"),
				})
			}
		})
		key.Close()
	}
	return found
}
