package optimize

import (
	"testing"
	"time"

	"blackbox/internal/winreg"
)

func TestStartupCanBeSwitchedOffAndBack(t *testing.T) {
	const name = "BlackboxTest"
	if err := winreg.SetUserText(runPath, name, `"C:\test\test.exe" -x`); err != nil {
		t.Fatal(err)
	}
	defer winreg.SetUserText(runPath, name, "")
	defer winreg.SetUserText(approvedPath+"Run", name, "")
	enabled := func() bool {
		for _, item := range Startup() {
			if item.ID == userRun+name {
				return item.Enabled && item.Program == "test.exe" && !item.Locked
			}
		}
		t.Fatal("the entry disappeared")
		return false
	}
	if !enabled() || SetStartup(userRun+name, false) != nil || enabled() || SetStartup(userRun+name, true) != nil || !enabled() {
		t.Fatal("the switch doesn't work")
	}
	if state := approvedState(false, time.Now()); len(state) != 12 || state[0] != 3 || state[11] == 0 {
		t.Fatalf("%v", state)
	}
}
