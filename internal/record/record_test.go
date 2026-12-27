package record

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 22, 23, 59, 50, 0, time.UTC).UnixMilli()

func sample(i int) Sample {
	return Sample{
		Time: start + int64(i)*2000, CPU: uint16(i), Mem: 500, Disk: 1000, GPU: NoGPU, NetIn: 70000, Lag: 3, Front: "game.exe",
		Procs: []Proc{{"game.exe", 700, 4096, 12}, {"żółw.exe", 1, 20, 300000}},
	}
}

func fill(t *testing.T, directory string, from, to int) {
	t.Helper()
	log, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	for i := from; i < to; i++ {
		if err := log.Append(sample(i)); err != nil {
			t.Fatal(err)
		}
	}
}

func read(t *testing.T, directory string, from, to int64) []Sample {
	t.Helper()
	log, _ := Open(directory)
	var all []Sample
	if err := log.Read(from, to, func(s Sample) bool { all = append(all, s); return true }); err != nil {
		t.Fatal(err)
	}
	return all
}

func TestSamplesSurviveRestartAndMidnight(t *testing.T) {
	directory := t.TempDir()
	fill(t, directory, 0, 4)
	fill(t, directory, 4, 12)
	all := read(t, directory, 0, start+1e6)
	if len(all) != 12 {
		t.Fatalf("%d samples read", len(all))
	}
	for i, got := range all {
		if !reflect.DeepEqual(got, sample(i)) {
			t.Fatalf("sample %d: %+v", i, got)
		}
	}
	if part := read(t, directory, start+4000, start+12000); len(part) != 5 || part[0].CPU != 2 {
		t.Fatalf("wrong range: %d", len(part))
	}
}

func TestPowerLossCostsAtMostTheLastSample(t *testing.T) {
	whole := t.TempDir()
	fill(t, whole, 0, 4)
	path := filepath.Join(whole, "2026-12-22.zapis")
	content, _ := os.ReadFile(path)
	for cut := len(content) - 1; cut > 0; cut -= 3 {
		directory := t.TempDir()
		os.WriteFile(filepath.Join(directory, "2026-12-22.zapis"), content[:cut], 0o600)
		before := len(read(t, directory, 0, start+1e6))
		fill(t, directory, 4, 5)
		after := read(t, directory, 0, start+1e6)
		if len(after) != before+1 || !reflect.DeepEqual(after[before], sample(4)) {
			t.Fatalf("cut at %d: there were %d, there are %d", cut, before, len(after))
		}
	}
}

func TestDamageDoesNotInventData(t *testing.T) {
	directory := t.TempDir()
	fill(t, directory, 0, 4)
	path := filepath.Join(directory, "2026-12-22.zapis")
	content, _ := os.ReadFile(path)
	for i := len(magic); i < len(content); i++ {
		broken := append([]byte{}, content...)
		broken[i] ^= 0x55
		os.WriteFile(path, broken, 0o600)
		for k, got := range read(t, directory, 0, start+1e6) {
			if !reflect.DeepEqual(got, sample(k)) {
				t.Fatalf("byte %d changed sample %d", i, k)
			}
		}
	}
}

func TestOldDaysAreForgotten(t *testing.T) {
	directory := t.TempDir()
	fill(t, directory, 0, 12)
	log, _ := Open(directory)
	if err := log.Forget(time.UnixMilli(start).Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if left := read(t, directory, 0, start+1e6); len(left) != 7 {
		t.Fatalf("%d left", len(left))
	}
}

func TestSensorsShareTheFileWithSamples(t *testing.T) {
	log, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC).UnixMilli()
	for i := range 10 {
		at := start + int64(i)*2000
		if err := log.Append(Sample{Time: at, CPU: 100, Front: "game.exe"}); err != nil {
			t.Fatal(err)
		}
		if err := log.AppendSensors(at+1, []Value{{"voltage|board|ATX|+12V", 12.1 + float32(i)}, {"temperature|cpu|Ryzen|Tctl", 60}}); err != nil {
			t.Fatal(err)
		}
	}
	log.Close()
	samples, readings := 0, 0
	err = log.ReadAll(start+4000, start+10_001, func(sample Sample) bool { samples++; return sample.Front == "game.exe" }, func(at int64, values []Value) bool {
		readings++
		if len(values) != 2 || values[0].ID != "voltage|board|ATX|+12V" || values[1].Value != 60 {
			t.Fatalf("%+v", values)
		}
		return true
	})
	if err != nil || samples != 4 || readings != 4 {
		t.Fatal(samples, readings, err)
	}
	only := 0
	log.Read(0, start+1_000_000, func(Sample) bool { only++; return true })
	if only != 10 {
		t.Fatal("sensors can't get in the way of reading samples:", only)
	}
}
