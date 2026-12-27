package events

import "testing"

func TestPackageLogs(t *testing.T) {
	event, known := parsePacman("[2026-12-20T18:03:11+0100] [ALPM] upgraded mesa (1:26.3.1-1 -> 1:26.3.2-1)")
	if !known || event.Title != "Zaktualizowany: mesa" || event.Detail != "1:26.3.1-1 → 1:26.3.2-1" || event.Time.UTC().Hour() != 17 {
		t.Fatalf("%+v", event)
	}
	if _, known := parsePacman("[2026-12-20T18:03:11+0100] [PACMAN] Running 'pacman -Syu'"); known {
		t.Fatal("polecenie to nie zmiana")
	}
	event, known = parseDpkg("2026-12-20 18:03:11 install wine:amd64 <none> 9.0")
	if !known || event.Title != "Zainstalowany: wine" || event.Detail != "9.0" {
		t.Fatalf("%+v", event)
	}
}

func TestKernelLog(t *testing.T) {
	found := parseKernel([]byte(`{"__REALTIME_TIMESTAMP":"1797978040375000","MESSAGE":"Out of memory: Killed process 4242 (Web Content) total-vm:1kB"}
{"__REALTIME_TIMESTAMP":"1797978040375000","MESSAGE":"usb 1-1: device descriptor read/64, error -71"}
{"__REALTIME_TIMESTAMP":"1797978041375000","MESSAGE":[1,2,3]}`))
	if len(found) != 1 || found[0].Title != "Zabrakło RAM-u, system zamknął: Web Content" {
		t.Fatalf("%+v", found)
	}
}
