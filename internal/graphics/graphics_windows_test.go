package graphics

import "testing"

func TestReadingNeverFails(t *testing.T) {
	t.Logf("%+v", Cards())
	reader := NewReader()
	for _, full := range []bool{false, true} {
		state, ok := reader.Read(full)
		t.Logf("%+v %v", state, ok)
	}
}
