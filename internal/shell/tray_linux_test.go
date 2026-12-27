package shell

import (
	"bufio"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"blackbox/internal/dbus"
)

// A real bus with a pretended panel: the icon has to register itself, give its menu and react to clicks.
func TestIconTalksToThePanel(t *testing.T) {
	daemon := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1")
	output, _ := daemon.StdoutPipe()
	if daemon.Start() != nil {
		t.Skip("no dbus-daemon")
	}
	defer daemon.Process.Kill()
	address, _ := bufio.NewReader(output).ReadString('\n')
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))

	opened, quit, on := make(chan bool, 4), make(chan bool, 4), false
	stop := make(chan struct{})
	defer close(stop)
	go showIcon(Tray{Open: func() { opened <- true }, Quit: func() { quit <- true }, Autostart: func() bool { return on }, SetAutostart: func(now bool) error { on = now; return nil }}, stop)
	time.Sleep(300 * time.Millisecond) // the icon is first and the panel comes later

	names := make(chan string, 4)
	panel, err := dbus.Open(func(call dbus.Message) (string, []any, string) {
		if call.Member == "RegisterStatusNotifierItem" {
			names <- argument[string](call, 0)
		}
		return "", nil, ""
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer panel.Close()
	panel.Call(busName, busPath, busName, "RequestName", "su", watcherName, uint32(0))
	var item string
	select {
	case item = <-names:
	case <-time.After(5 * time.Second):
		t.Fatal("the icon didn't register")
	}
	all, err := panel.Call(item, itemPath, everything, "GetAll", "s", itemFace)
	if err != nil || len(all[0].([]any)) < 10 {
		t.Fatal(err, all)
	}
	layout, err := panel.Call(item, menuPath, menuFace, "GetLayout", "iias", int32(0), int32(-1), []any{})
	if err != nil {
		t.Fatal(err)
	}
	if children := layout[1].([]any)[2].([]any); len(children) != 4 {
		t.Errorf("%v", children)
	}
	click := func(id int32) {
		if _, err := panel.Call(item, menuPath, menuFace, "Event", "isvu", id, "clicked", dbus.Variant{Type: "i", Value: int32(0)}, uint32(0)); err != nil {
			t.Error(err)
		}
	}
	click(itemAutostart)
	if !on {
		t.Error("autostart didn't change")
	}
	panel.Call(item, itemPath, itemFace, "Activate", "ii", int32(1), int32(1))
	click(itemQuit)
	for name, done := range map[string]chan bool{"open": opened, "quit": quit} {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error(name)
		}
	}
	if _, err := panel.Call(item, menuPath, menuFace, "Nonsense", ""); err == nil {
		t.Error("an unknown call worked")
	}
	if path := os.Getenv("BLACKBOX_ICON"); path != "" { // to look at it: BLACKBOX_ICON=/tmp/icon.raw
		os.WriteFile(path, draw(64), 0o600)
	}
}
