package frames

import (
	"math"
	"testing"
	"time"
)

func game(count int, usual time.Duration, special map[int]time.Duration) []time.Duration {
	moments := []time.Duration{0}
	for i := range count {
		length := usual
		if own, odd := special[i]; odd {
			length = own
		}
		moments = append(moments, moments[len(moments)-1]+length)
	}
	return moments
}

func TestNumbers(t *testing.T) {
	special := map[int]time.Duration{500: 60 * time.Millisecond, 501: 40 * time.Millisecond, 3000: 80 * time.Millisecond, 5000: 20 * time.Second}
	session := Analyze("game.exe", time.Unix(1_800_000_000, 0), game(10_000, 10*time.Millisecond, special))
	if session.Frames != 9999 || math.Abs(session.Average-99.85) > 0.1 || math.Abs(session.Played-100.14) > 0.1 {
		t.Errorf("%d %v %v: loading counted as a frame", session.Frames, session.Average, session.Played)
	}
	// The slowest percent is 99 frames: 60, 40, 80 and 96 ordinary ones.
	if want := 99 / (0.060 + 0.040 + 0.080 + 0.96); math.Abs(session.Low1-want) > 0.1 {
		t.Error(session.Low1, want)
	}
	if session.Many != 2 || session.Stutters[0].Took != 60 || session.Stutters[0].Usual != 10 || session.Stutters[1].At != 1_800_000_000_000+30_080 {
		t.Errorf("%+v", session.Stutters)
	}
	if len(session.Line) < 50 || len(session.Line) > lineDots+2 {
		t.Error(len(session.Line))
	}
	session.Explain(func(at int64) (string, bool) {
		return map[bool]string{true: "disk", false: ""}[at < 1_800_000_010_000], true
	})
	if len(session.Causes) != 1 || session.Causes[0] != (Cause{"disk", 1}) || !session.Stutters[1].Known {
		t.Errorf("%+v", session)
	}
}

func TestConstantBackgroundIsNoExcuse(t *testing.T) {
	special := map[int]time.Duration{}
	for i := 200; i < 9000; i += 400 {
		special[i] = 70 * time.Millisecond
	}
	session := Analyze("game", time.Unix(1_800_000_000, 0), game(10_000, 10*time.Millisecond, special))
	session.Explain(func(int64) (string, bool) { return "discord was working in the background", true })
	if len(session.Causes) != 0 || session.Stutters[0].Cause != "" || !session.Stutters[0].Known {
		t.Errorf("%+v", session.Causes)
	}
	bad := map[int64]bool{}
	for _, stutter := range session.Stutters[:10] {
		bad[stutter.At] = true
	}
	session.Explain(func(at int64) (string, bool) { return map[bool]string{true: "disk", false: ""}[bad[at]], true })
	if len(session.Causes) != 1 || session.Causes[0].Count != 10 {
		t.Errorf("%+v", session.Causes)
	}
}

func TestSteadySlowGameHasNoStutters(t *testing.T) {
	if session := Analyze("game", time.Now(), game(1000, 33*time.Millisecond, nil)); session.Many != 0 || math.Abs(session.Low1-session.Average) > 0.1 {
		t.Errorf("%+v", session)
	}
	if Analyze("game", time.Now(), game(50, time.Millisecond, nil)) != nil || Analyze("game", time.Now(), nil) != nil {
		t.Error("too few frames for a result")
	}
	many := map[int]time.Duration{}
	for i := 100; i < 20_000; i += 60 {
		many[i] = 50 * time.Millisecond
	}
	if session := Analyze("game", time.Now(), game(20_000, 8*time.Millisecond, many)); session.Many < 300 || len(session.Stutters) != mostStutters {
		t.Error(session.Many, len(session.Stutters))
	}
}
