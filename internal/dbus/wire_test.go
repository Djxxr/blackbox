package dbus

import (
	"encoding/binary"
	"reflect"
	"testing"
)

func TestValuesComeBackTheSame(t *testing.T) {
	types := "ya{sv}(ia{sv}av)asbua(iiay)"
	values := []any{
		byte(7), []any{[]any{"label", Variant{"s", "Open"}}, []any{"state", Variant{"i", int32(-1)}}},
		[]any{int32(3), []any{}, []any{Variant{"(ia{sv}av)", []any{int32(4), []any{[]any{"on", Variant{"b", true}}}, []any{}}}}},
		[]any{"one", "two"}, true, uint32(9), []any{[]any{int32(1), int32(1), []byte{1, 2, 3, 4}}},
	}
	var w writer
	if err := w.write(types, values); err != nil {
		t.Fatal(err)
	}
	got, err := (&reader{data: w.data, order: binary.LittleEndian}).read(types)
	if err != nil || !reflect.DeepEqual(got, values) {
		t.Fatalf("%v\n%#v\n%#v", err, got, values)
	}
	for cut := range w.data { // a cut message can't bring the program down
		(&reader{data: w.data[:cut], order: binary.LittleEndian}).read(types)
	}
	for _, bad := range []string{"(", "a", "z", "a{", "((i)"} {
		if _, err := (&reader{data: w.data, order: binary.LittleEndian}).read(bad); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	if (&writer{}).write("i", []any{"text"}) == nil || (&writer{}).write("ii", []any{int32(1)}) == nil {
		t.Error("a wrong value was accepted")
	}
}
