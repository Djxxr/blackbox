package record

import (
	"testing"
	"time"
)

func TestNetLivesBesideSamples(t *testing.T) {
	log, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	start := time.Now().Truncate(time.Hour).UnixMilli()
	for i := range int64(5) {
		if err := log.Append(Sample{Time: start + i*2000, CPU: 10}); err != nil {
			t.Fatal(err)
		}
		if err := log.AppendNet(Net{Time: start + i*2000, Link: WiFi, Router: 12, Internet: NoAnswer, DNS: NotAsked, Late: i == 3}); err != nil {
			t.Fatal(err)
		}
	}
	var nets []Net
	log.ReadNet(start+2000, start+6000, func(net Net) bool { nets = append(nets, net); return true })
	if len(nets) != 3 || nets[2] != (Net{start + 6000, WiFi, 12, NoAnswer, NotAsked, true}) {
		t.Errorf("%+v", nets)
	}
	samples := 0
	log.Read(start, start+8000, func(Sample) bool { samples++; return true })
	if samples != 5 {
		t.Error(samples)
	}
}
