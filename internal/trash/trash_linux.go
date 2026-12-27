// Package trash moves files to the system's bin, from where they can be restored.
package trash

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Put moves a file or folder to the bin by the freedesktop.org standard, so it shows up in the file manager.
func Put(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("a full path is needed")
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	base := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		base = filepath.Join(home, ".local/share")
	}
	bin := filepath.Join(base, "Trash")
	for _, folder := range []string{"files", "info"} {
		if err := os.MkdirAll(filepath.Join(bin, folder), 0o700); err != nil {
			return err
		}
	}
	name := filepath.Base(path)
	for try := 1; ; try++ {
		if try > 1 {
			name = fmt.Sprintf("%s.%d", filepath.Base(path), try)
		}
		// The file with the description is made first and takes the name, as the standard says.
		info, err := os.OpenFile(filepath.Join(bin, "info", name+".trashinfo"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) && try < 1000 {
			continue
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(info, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", (&url.URL{Path: path}).EscapedPath(), time.Now().Format("2006-01-02T15:04:05"))
		info.Close()
		if err = os.Rename(path, filepath.Join(bin, "files", name)); err != nil {
			os.Remove(info.Name())
			if errors.Is(err, syscall.EXDEV) {
				return errors.New("this place is on a different disk than the bin, so Blackbox leaves it alone")
			}
			return err
		}
		return nil
	}
}
