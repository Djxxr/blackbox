package phone

import (
	"os"
	"path/filepath"
)

func places() []string {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return nil
	}
	found, _ := filepath.Glob(filepath.Join(local, `Microsoft\WinGet\Packages\Google.PlatformTools_*\platform-tools\adb.exe`))
	return append(found, filepath.Join(local, `Microsoft\WinGet\Links\adb.exe`), filepath.Join(local, `Android\Sdk\platform-tools\adb.exe`))
}
