package self

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("AppImage exists only on Linux")
	}
	program, _ := os.Executable()
	t.Setenv("APPIMAGE", "/home/a/Blackbox.AppImage")
	for mount, want := range map[string]string{
		"":                    program,
		"/tmp/.mount_Blackb":  program, // inherited from an AppImage that started the installed program
		filepath.Dir(program): "/home/a/Blackbox.AppImage",
		filepath.Dir(program)[:len(filepath.Dir(program))-1]: program,
	} {
		t.Setenv("APPDIR", mount)
		if got, err := Path(); err != nil || got != want {
			t.Errorf("%q: %q, want %q (%v)", mount, got, want, err)
		}
	}
}
