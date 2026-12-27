// Package fresh carries the computer through a format: it saves programs and settings to one file,
// and on a fresh system puts them back.
//
// The file is an ordinary ZIP archive with the .blackbox extension, so it can be opened and checked without Blackbox.
package fresh

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"blackbox/internal/apps"
	"blackbox/internal/tune"
)

const (
	Extension    = ".blackbox"
	manifestName = "blackbox.json"
	format       = 1

	mostManifest = 8 << 20
	mostFile     = 256 << 20
	mostTotal    = 4 << 30
	mostFiles    = 100_000
	sniffLimit   = 512 << 10
)

// Profile is the description of the computer, that is everything except files from folders.
type Profile struct {
	Format   int                        `json:"format"`
	Made     time.Time                  `json:"made"`
	Computer string                     `json:"computer"`
	System   string                     `json:"system"` // windows albo linux
	Apps     []apps.App                 `json:"apps"`
	Tuning   []Setting                  `json:"tuning"`
	Startup  []Entry                    `json:"startup"`
	Folders  []Folder                   `json:"folders"`
	Settings map[string]json.RawMessage `json:"settings"` // settings of Blackbox itself, each file separately
}

type Setting struct {
	ID    string `json:"id"`
	Value string `json:"value"`
	Title string `json:"title"`
	Label string `json:"label"`
}

// Entry to program ze startupu.
type Entry struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
}

// Folder is a folder with settings. The path starts with the name of a place, e.g. {Roaming}, because the account name may change.
type Folder struct {
	Place   string `json:"place"`
	Name    string `json:"name"`
	Files   int    `json:"files"`
	Size    int64  `json:"size"`
	Skipped int    `json:"skipped"` // files skipped because they might have held passwords or keys
}

var (
	// Such files are never in a profile, even when someone points to their folder.
	secretFile = regexp.MustCompile(`(?i)(^|[._-])(id_(rsa|dsa|ecdsa|ed25519)|passw(or)?ds?|secrets?|tokens?|credentials?|cookies?|wallet|keystore|keychain|vault)([._-]|$)|` +
		`\.(pem|key|pfx|p12|kdbx?|ppk|jks|keystore|asc|gpg|ovpn|rdp)$|^(login data|web data|local state|cookies|logins\.json|key[34]\.db|signons\.sqlite|\.env.*|\.netrc|\.pgpass|\.git-credentials|auth\.json|accounts?\.json|launcher_accounts.*|sitemanager\.xml|recentservers\.xml|hosts\.yml)$`)
	secretFolder = regexp.MustCompile(`(?i)^(\.ssh|\.gnupg|\.aws|\.azure|\.kube|\.docker|\.password-store|session storage|local storage|indexeddb|leveldb|cookies|keyrings|credentials|protect|vault|crypto)$`)
	secretText   = regexp.MustCompile(`(?i)-----BEGIN [A-Z ]*PRIVATE KEY-----|["']?(api[_-]?key|access[_-]?token|auth[_-]?token|refresh[_-]?token|client[_-]?secret|password|passwd|secret|token)["']?\s*[:=]\s*["']?[^\s"',;<>{}]{8,}`)
	bulkyFolder  = regexp.MustCompile(`(?i)^(cache|cache_data|code cache|gpucache|dawncache|shadercache|cacheddata|crashpad|logs?|temp|tmp|node_modules|__pycache__|blob_storage|service worker|crashes|backups?)$`)
	// Whole browser profiles are mostly passwords, cookies and sessions.
	// The system runs programs from these places by itself, so a file from outside can't put anything there.
	launchers = regexp.MustCompile(`(?i)(^|/)(autostart|systemd|start menu|startup|environment\.d|plasma-workspace)(/|$)`)
	browsers  = regexp.MustCompile(`(?i)(google.chrome|chromium|brave|microsoft.edge|mozilla|firefox|opera|vivaldi|discord|telegram|signal|bitwarden|1password|keepass|exodus|electrum|metamask)`)
)

var errSecret = errors.New("this folder holds passwords or sessions, so Blackbox doesn't save it. Browsers and messengers have their own sync")

// Place is a place that means the same on every computer.
type Place struct{ Name, Path string }

// locate turns a full path into a place and the rest.
func locate(path string) (Folder, error) {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) {
		return Folder{}, errors.New("enter the full path")
	}
	for _, place := range Places() {
		inside, err := filepath.Rel(place.Path, path)
		if err != nil || place.Path == "" || inside == "." || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
			continue
		}
		for part := range strings.SplitSeq(filepath.ToSlash(inside), "/") {
			if secretFolder.MatchString(part) {
				return Folder{}, errSecret
			}
		}
		if browsers.MatchString(filepath.ToSlash(inside)) {
			return Folder{}, errSecret
		}
		if launchers.MatchString(filepath.ToSlash(inside)) {
			return Folder{}, errors.New("the system starts programs from here by itself, so Blackbox doesn't carry this over")
		}
		return Folder{Place: place.Name, Name: filepath.ToSlash(inside)}, nil
	}
	return Folder{}, errors.New("choose a folder from your account, e.g. from AppData, Documents or .config")
}

func (f Folder) path() (string, error) {
	if !filepath.IsLocal(filepath.FromSlash(f.Name)) {
		return "", errors.New("invalid path in the profile")
	}
	for _, place := range Places() {
		if place.Name == f.Place && place.Path != "" {
			return filepath.Join(place.Path, filepath.FromSlash(f.Name)), nil
		}
	}
	return "", fmt.Errorf("this system has no place called %s", f.Place)
}

// Suggest gives the folders with settings of known programs that are here.
func Suggest() []string {
	found := []string{}
	for _, known := range knownFolders {
		for _, place := range Places() {
			if place.Name != known[0] || place.Path == "" {
				continue
			}
			path := filepath.Join(place.Path, filepath.FromSlash(known[1]))
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				found = append(found, path)
			}
		}
	}
	return found
}

// Skip is a file that isn't in the profile, and the reason.
type Skip struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// Save writes the profile and folders to a file. A temporary file comes first, so the previous profile survives a failed save.
func Save(target string, profile Profile, folders []string, progress func(string)) (Profile, []Skip, error) {
	profile.Format, profile.Made, profile.System = format, time.Now(), runtime.GOOS
	profile.Computer, _ = os.Hostname()
	skipped := []Skip{}
	profile.Folders = []Folder{}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return profile, skipped, err
	}
	temporary := target + ".new"
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return profile, skipped, err
	}
	defer os.Remove(temporary)
	defer file.Close()
	archive := zip.NewWriter(file)
	total, files := int64(0), 0
	for i, path := range folders {
		folder, err := locate(path)
		if err != nil {
			skipped = append(skipped, Skip{path, err.Error()})
			continue
		}
		progress(folder.Name)
		err = filepath.WalkDir(path, func(at string, entry fs.DirEntry, err error) error {
			if err != nil {
				skipped = append(skipped, Skip{at, "can't be read"})
				if entry != nil && entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			name := entry.Name()
			if entry.IsDir() {
				switch {
				case at == path:
				case launchers.MatchString(name):
					skipped = append(skipped, Skip{at, "the system starts programs from here by itself"})
					return filepath.SkipDir
				case secretFolder.MatchString(name), browsers.MatchString(name):
					folder.Skipped++
					skipped = append(skipped, Skip{at, "passwords or sessions"})
					return filepath.SkipDir
				case bulkyFolder.MatchString(name): // will be made again by itself
					return filepath.SkipDir
				}
				return nil
			}
			info, err := entry.Info()
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
			if why := risky(at, name, info.Size()); why != "" {
				folder.Skipped++
				skipped = append(skipped, Skip{at, why})
				return nil
			}
			if total += info.Size(); total > mostTotal {
				return errors.New("these folders are over 4 GB in total. Keep just the settings and copy large files separately")
			}
			if files++; files > mostFiles {
				return errors.New("there are too many files in these folders")
			}
			inside, _ := filepath.Rel(path, at)
			if err := pack(archive, at, fmt.Sprintf("folders/%d/%s", i, filepath.ToSlash(inside)), info); err != nil {
				skipped = append(skipped, Skip{at, "the file is in use"})
				return nil
			}
			folder.Files++
			folder.Size += info.Size()
			return nil
		})
		if err != nil {
			return profile, skipped, err
		}
		folder.Name = fmt.Sprintf("%d:%s", i, folder.Name) // the number joins the description with the files in the archive
		profile.Folders = append(profile.Folders, folder)
	}
	content, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return profile, skipped, err
	}
	writer, err := archive.Create(manifestName)
	if err == nil {
		_, err = writer.Write(content)
	}
	if err = errors.Join(err, archive.Close(), file.Sync(), file.Close()); err != nil {
		return profile, skipped, err
	}
	return profile, skipped, os.Rename(temporary, target)
}

// risky says why a file can't be saved. Empty text means that it can.
func risky(path, name string, size int64) string {
	if secretFile.MatchString(name) {
		return "the name suggests passwords or keys"
	}
	if size > mostFile {
		return "file too large"
	}
	if size > sniffLimit {
		return ""
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "can't be read"
	}
	if !bytes.Contains(content[:min(len(content), 1024)], []byte{0}) && secretText.Match(content) {
		return "it contains something that looks like a password or token"
	}
	return ""
}

func pack(archive *zip.Writer, path, name string, info fs.FileInfo) error {
	source, err := os.Open(path) // open first, so that a busy file doesn't leave an empty entry
	if err != nil {
		return err
	}
	defer source.Close()
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name, header.Method = name, zip.Deflate
	writer, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(writer, source)
	return err
}

// Read reads the description from the file. The file may have come from anywhere, so nothing in it is certain.
func Read(path string) (Profile, error) {
	var profile Profile
	archive, err := zip.OpenReader(path)
	if err != nil {
		return profile, errors.New("this isn't a Blackbox profile")
	}
	defer archive.Close()
	file, err := archive.Open(manifestName)
	if err != nil {
		return profile, errors.New("this isn't a Blackbox profile")
	}
	defer file.Close()
	if err := json.NewDecoder(io.LimitReader(file, mostManifest)).Decode(&profile); err != nil {
		return profile, errors.New("the profile is damaged")
	}
	if profile.Format > format {
		return profile, errors.New("a newer version of Blackbox made this profile. Update it first")
	}
	profile.Apps = slices.DeleteFunc(profile.Apps, func(app apps.App) bool { return !apps.Proper(app.ID) })
	return profile, nil
}

// unpack restores one folder. The one that is already here goes to the bin first.
func unpack(path string, folder Folder, put func(string) error) error {
	number, name, found := strings.Cut(folder.Name, ":")
	if !found {
		return errors.New("invalid folder description")
	}
	folder.Name = name
	if _, err := locateName(folder); err != nil {
		return err
	}
	target, err := folder.path()
	if err != nil {
		return err
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer archive.Close()
	if _, err := os.Lstat(target); err == nil {
		if err := put(target); err != nil {
			return fmt.Errorf("the current folder can't be moved to the bin: %w", err)
		}
	}
	prefix := "folders/" + number + "/"
	total := int64(0)
	for _, entry := range archive.File {
		inside, ours := strings.CutPrefix(entry.Name, prefix)
		if !ours || strings.HasSuffix(inside, "/") {
			continue
		}
		inside = filepath.FromSlash(inside)
		if !filepath.IsLocal(inside) || strings.ContainsRune(inside, ':') {
			return errors.New("the profile tries to write a file outside the folder, so I'm stopping")
		}
		if launchers.MatchString(filepath.ToSlash(filepath.Join(folder.Name, inside))) {
			continue
		}
		if total += int64(entry.UncompressedSize64); total > mostTotal || entry.UncompressedSize64 > mostFile {
			return errors.New("a folder in the profile is suspiciously large")
		}
		if err := extract(entry, filepath.Join(target, inside)); err != nil {
			return err
		}
	}
	return nil
}

// locateName checks the description from the file by the same rules as a path given when saving.
func locateName(folder Folder) (Folder, error) {
	path, err := folder.path()
	if err != nil {
		return folder, err
	}
	return locate(path)
}

func extract(entry *zip.File, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	source, err := entry.Open()
	if err != nil {
		return err
	}
	defer source.Close()
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, io.LimitReader(source, mostFile))
	if err = errors.Join(err, file.Close()); err == nil {
		os.Chtimes(target, time.Now(), entry.Modified)
	}
	return err
}

// Settings describes system settings in words, so that the plan can be read also without Blackbox.
func Settings(items []tune.Item) []Setting {
	settings := []Setting{}
	for _, item := range items {
		if len(item.Options) == 0 || strings.HasPrefix(item.Current, "raw:") {
			continue
		}
		for _, option := range item.Options {
			if option.Value == item.Current {
				settings = append(settings, Setting{item.ID, item.Current, item.Title, option.Label})
			}
		}
	}
	return settings
}
