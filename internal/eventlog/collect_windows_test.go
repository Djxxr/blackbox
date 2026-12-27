package eventlog

import "testing"

const rendered = `<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Microsoft-Windows-DistributedCOM' Guid='{1b562e86}'/><EventID Qualifiers='0'>10016</EventID><Level>3</Level><TimeCreated SystemTime='2026-12-25T18:55:02.1234567Z'/><Channel>System</Channel></System><EventData><Data Name='param1'>a</Data></EventData><RenderingInfo Culture='pl-PL'><Message>Ustawienia uprawnień &lt;nie&gt; udzielają</Message><Level>Ostrzeżenie</Level></RenderingInfo></Event><Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Program'/><EventID>5</EventID><Level>2</Level><TimeCreated SystemTime='2026-12-25T18:50:00Z'/><Channel>Application</Channel></System><EventData><Data>raz</Data><Data>dwa</Data></EventData></Event>`

func TestRenderedEntries(t *testing.T) {
	entries := parse([]byte(rendered))
	if len(entries) != 2 {
		t.Fatalf("%+v", entries)
	}
	if first := entries[0]; first.ID != 10016 || first.Level != Warning || first.Log != "System" || first.Message != "Ustawienia uprawnień <nie> udzielają" {
		t.Errorf("%+v", first)
	}
	if entries[1].Message != "raz, dwa" {
		t.Errorf("bez opisu zostają wartości: %+v", entries[1])
	}
}
