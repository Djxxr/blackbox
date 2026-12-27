package events

import "testing"

func TestBlueScreenHasOneCodeWhateverTheSource(t *testing.T) {
	const space = `xmlns='http://schemas.microsoft.com/win/2004/08/events/event'`
	found := parse([]byte(`<Event ` + space + `><System><Provider Name='Microsoft-Windows-Kernel-Power'/><EventID>41</EventID><TimeCreated SystemTime='2026-12-22T20:41:00Z'/></System><EventData><Data Name='BugcheckCode'>307</Data></EventData></Event>
<Event ` + space + `><System><Provider Name='Microsoft-Windows-WER-SystemErrorReporting'/><EventID>1001</EventID><TimeCreated SystemTime='2026-12-22T20:42:00Z'/></System><EventData><Data Name='param1'>0x00000133 (0x0000000000000001, 0x0000000000001e00)</Data><Data Name='param2'>C:\Windows\MEMORY.DMP</Data></EventData></Event>`))
	if len(found) != 2 || found[0].Code != "0x133" || found[1].Code != "0x133" || found[1].Field("param2") != `C:\Windows\MEMORY.DMP` {
		t.Fatalf("%+v", found)
	}
}

func TestEventsAreDescribed(t *testing.T) {
	const space = `xmlns='http://schemas.microsoft.com/win/2004/08/events/event'`
	output := `<Event ` + space + `><System><Provider Name='Application Error'/><EventID>1000</EventID><TimeCreated SystemTime='2026-12-22T20:40:12.1234567Z'/></System><EventData><Data>game.exe</Data><Data>1.0</Data><Data>abc</Data><Data>nvwgf2umx.dll</Data><Data>32.0</Data><Data>def</Data><Data>c0000005</Data></EventData></Event>
<Event ` + space + `><System><Provider Name='Microsoft-Windows-Kernel-Power'/><EventID>41</EventID><TimeCreated SystemTime='2026-12-22T20:41:00Z'/></System><EventData><Data Name='BugcheckCode'>0</Data></EventData></Event>
<Event ` + space + `><System><Provider Name='Microsoft-Windows-WindowsUpdateClient'/><EventID>19</EventID><TimeCreated SystemTime='2026-12-22T20:42:00Z'/></System><EventData><Data Name='updateTitle'>NVIDIA - Display</Data></EventData></Event>`
	found := parse([]byte(output))
	if len(found) != 3 {
		t.Fatalf("%+v", found)
	}
	if found[0].Title != "Crash: game.exe" || found[0].Module != "nvwgf2umx.dll" || found[0].Code != "0xc0000005" || found[0].Time.Minute() != 40 {
		t.Fatalf("%+v", found[0])
	}
	if found[1].Kind != Power || found[1].Type != PowerLoss || found[2].Detail != "NVIDIA - Display" {
		t.Fatalf("%+v", found)
	}
}

// An entry from a real computer: Windows 11 names the suspected driver itself.
func TestSuspectedDriverIsRead(t *testing.T) {
	found := parse([]byte(`<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Microsoft-Windows-WER-SystemErrorReporting'/><EventID>1019</EventID><Level>2</Level><TimeCreated SystemTime='2026-12-25T18:55:42.3936147Z'/></System><EventData><Data Name='SuspectedDriver'>Ntfs.sys</Data></EventData></Event>`))
	if len(found) != 1 || found[0].Type != Suspect || found[0].Module != "Ntfs.sys" {
		t.Fatalf("%+v", found)
	}
}
