package cooling

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestServiceChecksEveryRequest(t *testing.T) {
	board, c, _, _ := begin(t)
	say := func(text string) answer {
		here, there := net.Pipe()
		go func() { c.serveOne(there); there.Close() }()
		go here.Write([]byte(text + "\n"))
		line, err := bufio.NewReader(here).ReadBytes('\n')
		if err != nil {
			t.Fatal(text, err)
		}
		var reply answer
		json.Unmarshal(line, &reply)
		return reply
	}
	for _, bad := range []string{`{}`, `garbage`, `{"do":"config"}`, `{"do":"config","config":{"on":true,"profile":"x"}}`, `{"do":"find","fan":"t:cpu"}`, `{"do":"calibrate","fan":"../x"}`, `{"do":"game","game":"a\\b"}`} {
		if say(bad).Failure == "" {
			t.Error(bad)
		}
	}
	if reply := say(`{"do":"state"}`); reply.Failure != "" || reply.State.Board != "udawana" || reply.State.Phase != Watching {
		t.Errorf("%+v", reply)
	}
	if board.writes != 0 {
		t.Error("bad commands saved something")
	}
	enable(t, c, nil)
	config := c.State().Config
	config.Fans[0].Calibration = &Calibration{Start: 1}
	content, _ := json.Marshal(request{Do: "config", Config: &config})
	if reply := say(string(content)); reply.Failure != "" || reply.State.Config.Fans[0].Calibration != nil {
		t.Error("the window gave its own calibration result", reply.Failure)
	}
	if strings.Contains(string(content), "null,null") {
		t.Error(string(content))
	}
}
