package stress

import (
	"testing"
	"time"
)

func TestVectorsAgreeWithPlainMath(t *testing.T) {
	if !vectors {
		t.Skip("this processor doesn't have AVX with FMA")
	}
	fast, offsets := start()
	slow := fast
	squares(&fast, &offsets, 5000)
	plainSquares(&slow, &offsets, 5000)
	if fast != slow {
		t.Error("both ways have to give exactly the same result")
	}
	for _, value := range fast {
		if value < -2 || value > 2 {
			t.Errorf("the sequence ran away: %v", value)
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
		t.Error("the error was lost")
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
			t.Errorf("%s: one piece takes %v, so stopping would be too slow", kernel.name, took)
		}
		t.Log(kernel.name, took)
	}
}
