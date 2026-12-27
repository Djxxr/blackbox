package box

import (
	"testing"
	"time"

	"blackbox/internal/network"
	"blackbox/internal/record"
)

func TestNetworkBlamesOwnDownload(t *testing.T) {
	box := opened(t)
	start := time.Now().Add(-time.Hour).UnixMilli()
	for i := range int64(600) {
		at := start + i*5000
		net := record.Net{Time: at, Link: record.Cable, Router: 10, Internet: 150, DNS: record.NotAsked}
		sample := record.Sample{Time: at, NetIn: 100, GPU: record.NoGPU}
		if i >= 300 && i < 330 { // a download using the whole link
			net.Internet, sample.NetIn = 3000, 90_000
		}
		if err := box.samples.Append(sample); err != nil {
			t.Fatal(err)
		}
		if err := box.samples.AppendNet(net); err != nil {
			t.Fatal(err)
		}
	}
	result, err := box.Network(start, start+3_600_000)
	if err != nil || len(result.Episodes) != 1 {
		t.Fatalf("%v %+v", err, result.Episodes)
	}
	if fall := result.Episodes[0]; fall.Culprit != network.Internet || !fall.Busy || fall.Own < 80_000 || fall.Worst != 3000 {
		t.Errorf("%+v", fall)
	}
	if result.On || result.Verdict.Title != "" {
		t.Error("wyłączone sprawdzanie nie może niczego orzekać")
	}
	if result.Measured < 45*60_000 {
		t.Error(result.Measured)
	}
}

func TestNetworkIsOffUntilChosen(t *testing.T) {
	if opened(t).settings.Get().Network {
		t.Error("sprawdzanie sieci wysyła dane, więc nie może działać bez zgody")
	}
}
