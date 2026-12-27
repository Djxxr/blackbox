package winreg

import (
	"syscall"
	"testing"
)

func TestTextOnAFreshAccount(t *testing.T) {
	const path = `SOFTWARE\BlackboxTest\Fresh`
	if err := SetUserText(path, "a", ""); err != nil {
		t.Fatal("removing from a key that doesn't exist: ", err)
	}
	if err := SetUserText(path, "a", "zażółć"); err != nil {
		t.Fatal(err)
	}
	key, err := Open(syscall.HKEY_CURRENT_USER, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	if got := key.Text("a"); got != "zażółć" {
		t.Fatalf("%q", got)
	}
	if err := SetUserText(path, "a", ""); err != nil || key.Text("a") != "" {
		t.Fatal(err)
	}
}
