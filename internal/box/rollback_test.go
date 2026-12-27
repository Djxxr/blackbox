package box

import (
	"testing"
	"time"
)

func TestRollbackIsJudgedHonestly(t *testing.T) {
	now := time.Now()
	day := func(back float64) time.Time { return now.Add(-time.Duration(back * 24 * float64(time.Hour))) }
	for name, one := range map[string]struct {
		undone Undone
		times  []int64
		want   string
	}{
		"too early":              {Undone{At: day(2), Pace: 0.5}, []int64{day(3).UnixMilli()}, ""},
		"long enough":            {Undone{At: day(8), Pace: 2}, []int64{day(9).UnixMilli()}, "yes"},
		"rare, so wait longer":   {Undone{At: day(8), Pace: 5}, []int64{day(9).UnixMilli()}, ""},
		"it came back":           {Undone{At: day(8), Pace: 2}, []int64{day(1).UnixMilli(), day(9).UnixMilli()}, "no"},
		"no trace of it anymore": {Undone{At: day(30), Pace: 1}, nil, "yes"},
	} {
		if got := judged(one.undone, one.times, now); got.Helped != one.want || got.Note == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
