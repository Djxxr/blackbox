package cooling

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestPipeServesOnlyKnownUser(t *testing.T) {
	if os.Getenv("WINEDEBUG") == "" {
		t.Skip("the test writes to HKLM, so it runs only in Wine")
	}
	defer definition.Forget(userValue)
	definition.Remember(userValue, "S-1-1-0") // everyone
	if _, err := listen(nil); err == nil {
		t.Fatal("too broad an account was accepted")
	}
	if _, err := Ask(); err != ErrMissing {
		t.Fatal(err)
	}
	user, err := User()
	if err != nil {
		t.Fatal(err)
	}
	if !sidShape.MatchString(user) {
		t.Skip("the Wine account has another SID:", user)
	}
	definition.Remember(userValue, user)
	board, c, _, _ := begin(t)
	c.Version = "test"
	if _, err := listen(func(connection readWriter) { c.serveOne(connection) }); err != nil {
		t.Fatal(err)
	}
	state, err := Ask()
	if err != nil || state.Version != "test" || len(state.Live) != 3 {
		t.Fatalf("%v %+v", err, state)
	}
	config := state.Config
	config.On = true
	for i := range config.Fans {
		config.Fans[i].On = true
	}
	if state, err = Send(config); err != nil || state.Phase != Driving {
		t.Fatal(err, state.Phase)
	}
	c.Work(time.Now())
	config.Fans[2].MayStop = true
	if _, err = Send(config); err == nil || !strings.Contains(err.Error(), "pump") {
		t.Error(err)
	}
	for range 30 {
		if _, err := Ask(); err != nil {
			t.Fatal(err)
		}
	}
	if board.writes == 0 {
		t.Error("nothing was saved")
	}
}
