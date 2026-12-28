// Package self finds the file to run when Blackbox starts itself again.
package self

import (
	"os"
	"path/filepath"
	"strings"
)

// Path returns the AppImage instead of the program inside it. The mount is gone after exit, and root can't read it.
func Path() (string, error) {
	program, err := os.Executable()
	image, mount := os.Getenv("APPIMAGE"), os.Getenv("APPDIR")
	if err == nil && filepath.IsAbs(image) && mount != "" && strings.HasPrefix(program, filepath.Clean(mount)+"/") {
		return image, nil
	}
	return program, err
}
