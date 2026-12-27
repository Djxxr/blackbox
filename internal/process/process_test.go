package process

import (
	"os/exec"
	"runtime"
	"testing"

	"blackbox/internal/meter"
)

func launch(t *testing.T) (*exec.Cmd, meter.Group) {
	name, arguments := "sleep", []string{"60"}
	if runtime.GOOS == "windows" {
		name, arguments = "ping.exe", []string{"-n", "60", "127.0.0.1"}
	}
	command := exec.Command(name, arguments...)
	if err := command.Start(); err != nil {
		t.Skip(err)
	}
	go command.Wait()
	t.Cleanup(func() { command.Process.Kill() })
	groups, err := meter.NewWatch().Groups()
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range groups {
		for _, id := range group.IDs {
			if int(id.PID) == command.Process.Pid {
				return command, meter.Group{Name: group.Name, IDs: []meter.ID{id}}
			}
		}
	}
	t.Fatal("programu nie ma na liście")
	return nil, meter.Group{}
}

func TestForceEndsProgram(t *testing.T) {
	_, group := launch(t)
	if !alive(group.IDs[0]) {
		t.Fatal("działa, a uznany za zamknięty")
	}
	if left, err := End(group, true); left != 0 || err != nil {
		t.Errorf("%d %v", left, err)
	}
}

func TestReusedNumberIsAnotherProgram(t *testing.T) {
	_, group := launch(t)
	stranger := meter.ID{PID: group.IDs[0].PID, Start: group.IDs[0].Start + 1}
	if alive(stranger) || kill(stranger) == nil {
		t.Error("zamknąłby obcy program")
	}
	if !alive(group.IDs[0]) {
		t.Error("obcy program zginął")
	}
}

func TestSystemProgramsAreUntouchable(t *testing.T) {
	name := map[string]string{"windows": "LSASS.EXE", "linux": "systemd"}[runtime.GOOS]
	if left, err := End(meter.Group{Name: name, IDs: []meter.ID{{PID: 999999}}}, true); err != ErrProtected || left != 1 {
		t.Error(left, err)
	}
}

func TestQuietAndBack(t *testing.T) {
	if !CanQuiet {
		t.Skip("tylko Windows")
	}
	_, group := launch(t)
	was, err := Quiet(group.IDs[0])
	if err != nil || was == 0 { // zwykłe albo takie, jakie program odziedziczył
		t.Fatal(was, err)
	}
	if err := Normal(group.IDs[0], was); err != nil || IsQuiet(group.IDs[0]) {
		t.Error(err)
	}
}
