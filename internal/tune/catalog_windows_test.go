package tune

import (
	"strings"
	"testing"

	"blackbox/internal/winreg"
)

// The test writes to the real registry, so it restores every value right away. It skips administrator settings when it has no rights.
func TestEverySettingCanBeChangedAndRestored(t *testing.T) {
	for _, tweak := range catalog() {
		before, err := tweak.read()
		if err != nil {
			t.Logf("%s: not on this computer (%v)", tweak.ID, err)
			continue
		}
		if !strings.HasPrefix(before, raw) && !tweak.accepts(before) {
			t.Errorf("%s: the value %q isn't on the list", tweak.ID, before)
		}
		for _, option := range tweak.Options {
			if option.Value == before {
				continue
			}
			if err := tweak.write(option.Value); err != nil {
				t.Logf("%s=%s: %v", tweak.ID, option.Value, err)
				continue
			}
			if now, _ := tweak.read(); now != option.Value {
				t.Errorf("%s: after writing %s there is %s", tweak.ID, option.Value, now)
			}
		}
		if err := tweak.write(before); err != nil {
			t.Logf("%s: %v", tweak.ID, err)
		}
		if now, _ := tweak.read(); now != before {
			t.Errorf("%s: instead of %s, %s came back", tweak.ID, before, now)
		}
		t.Logf("%s: %s", tweak.ID, before)
	}
}

func TestUsualValueLeavesNoTrace(t *testing.T) {
	entry := number{winreg.User, `Software\BlackboxTest`, "Value", 1}
	if err := entry.set(0, false); err != nil || entry.get() != 0 || !entry.exists() {
		t.Fatal(err)
	}
	if err := entry.set(1, false); err != nil || entry.get() != 1 || entry.exists() {
		t.Error("an ordinary value shouldn't stay in the registry", err)
	}
	if err := entry.set(1, true); err != nil || !entry.exists() {
		t.Error("this value has to be written explicitly", err)
	}
	winreg.DeleteValue(winreg.User, `Software\BlackboxTest`, "Value")
}

func TestOtherGraphicsSettingsSurvive(t *testing.T) {
	const name = "DirectXUserGlobalSettings"
	winreg.SetText(winreg.User, directX, name, "VRROptimizeEnable=0;SwapEffectUpgradeEnable=0;")
	defer winreg.DeleteValue(winreg.User, directX, name)
	if err := windowedGames().write("on"); err != nil {
		t.Fatal(err)
	}
	key, err := winreg.Open(winreg.User, directX, winreg.View64)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	if text := key.Text(name); text != "VRROptimizeEnable=0;SwapEffectUpgradeEnable=1;" {
		t.Error(text)
	}
}

func TestGatherSurvives(t *testing.T) {
	facts := Gather()
	if facts.Uptime <= 0 {
		t.Error("no time since boot")
	}
	t.Logf("%+v", facts)
}
