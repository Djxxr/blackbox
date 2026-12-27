package stress

import (
	"testing"
	"time"
)

func TestVectorsAgreeWithPlainMath(t *testing.T) {
	if !vectors {
		t.Skip("ten procesor nie ma AVX of FMA")
	}
	fast, offsets := start()
	slow := fast
	squares(&fast, &offsets, 5000)
	plainSquares(&slow, &offsets, 5000)
	if fast != slow {
		t.Error("obie drogi muszą dać dokładnie ten sam wynik")
	}
	for _, value := range fast {
		if value < -2 || value > 2 {
			t.Errorf("ciąg uciekł: %v", value)
		}
	}
}

// A single flipped bit has to change the result, otherwise the test would detect nothing.
func TestOneWrongBitChangesTheResult(t *testing.T) {
	right, offsets := start()
	wrong := right
	wrong[17] += 1e-15
	squares(&right, &offsets, 2000)
	squares(&wrong, &offsets, 2000)
	if fold(&right) == fold(&wrong) {
		t.Error("błąd przepadł")
	}
}

func TestKernelsRepeatThemselves(t *testing.T) {
	scratch := make([]byte, hashSize)
	for _, kernel := range kernels {
		started := time.Now()
		first := kernel.run(scratch)
		took := time.Since(started)
		if first != kernel.run(scratch) {
			t.Errorf("%s: two different results", kernel.name)
		}
		if took > 2*time.Second {
			t.Errorf("%s: jeden kawałek trwa %v, więc przerwanie byłoby za wolne", kernel.name, took)
		}
		t.Log(kernel.name, took)
	}
}
