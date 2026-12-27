package run

import "testing"

func TestEveryEncodingBecomesUTF8(t *testing.T) {
	for _, output := range []string{"zażółć <a>", "\xff\xfez\x00a\x00|\x01\xf3\x00\x42\x01\x07\x01 \x00<\x00a\x00>\x00", "z\x00a\x00|\x01\xf3\x00\x42\x01\x07\x01 \x00<\x00a\x00>\x00"} {
		if got := string(Decode([]byte(output))); got != "zażółć <a>" {
			t.Errorf("%q", got)
		}
	}
	if got := Decode([]byte("kopia\xa5 <a>")); string(got[len(got)-4:]) != " <a>" {
		t.Errorf("%q", got)
	}
}
