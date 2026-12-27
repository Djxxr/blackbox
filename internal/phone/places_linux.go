package phone

import (
	"os"
	"path/filepath"
)

func places() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(home, "Android/Sdk/platform-tools/adb"), "/opt/android-sdk/platform-tools/adb"}
}
