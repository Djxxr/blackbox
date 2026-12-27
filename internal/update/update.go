// Package update checks whether there is a newer version, downloads it and checks the signature. Nothing happens without a click.
//
// The address and public key are put in when a release is built (see tools/release). A build without them connects nowhere.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var (
	Address string // https, the file with the signed description of the release
	Key     string // ed25519 public key, base64
	Home    string // the project page, for reading the code
	Commit  string // the commit this program was built from
)

const (
	mostDescription = 64 << 10
	mostProgram     = 200 << 20
	readLimit       = 20 * time.Second
	loadLimit       = 15 * time.Minute
)

// Release describes one release.
type Release struct {
	Version string              `json:"version"`
	News    map[string][]string `json:"news"`  // language → what changed
	Files   map[string]File     `json:"files"` // the key is the system, e.g. windows
	Commit  string              `json:"commit,omitempty"`
}

type File struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Signed is the description together with its signature. The content is text, so that the signature covers exactly these bytes.
type Signed struct {
	Release   string `json:"release"`
	Signature string `json:"signature"`
}

func Available() bool { return Address != "" && Key != "" }

var commitShape = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// Code is the page with everything that changed in the code between this program and the release. Without commits it's the whole project.
func Code(release Release) string {
	switch {
	case !strings.HasPrefix(Home, "https://"):
		return ""
	case commitShape.MatchString(Commit) && commitShape.MatchString(release.Commit):
		return Home + "/compare/" + Commit + "..." + release.Commit
	case commitShape.MatchString(release.Commit):
		return Home + "/tree/" + release.Commit
	}
	return Home
}

// Sign signs the description of a release.
func Sign(release Release, key ed25519.PrivateKey) ([]byte, error) {
	content, err := json.Marshal(release)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(Signed{string(content), base64.StdEncoding.EncodeToString(ed25519.Sign(key, content))}, "", "  ")
}

// Verify checks the signature and only then reads the content.
func Verify(content []byte) (Release, error) {
	var signed Signed
	var release Release
	if err := json.Unmarshal(content, &signed); err != nil {
		return release, errors.New("the release description is damaged")
	}
	key, err := base64.StdEncoding.DecodeString(Key)
	signature, failure := base64.StdEncoding.DecodeString(signed.Signature)
	if err != nil || failure != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, []byte(signed.Release), signature) {
		return release, errors.New("the release signature doesn't match, so Blackbox won't use it")
	}
	if err := json.Unmarshal([]byte(signed.Release), &release); err != nil {
		return release, errors.New("the release description is damaged")
	}
	return release, nil
}

func get(ctx context.Context, address string) (*http.Response, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" {
		return nil, errors.New("the update address has to use https")
	}
	request, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Blackbox") // without the version and system
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("the server responded: %s", response.Status)
	}
	return response, nil
}

var client = &http.Client{CheckRedirect: func(request *http.Request, via []*http.Request) error {
	if request.URL.Scheme != "https" || len(via) > 5 {
		return errors.New("redirect away from https")
	}
	return nil
}}

// Check asks about the newest release. It also returns the raw description, because the signature is checked once more when installing.
func Check(ctx context.Context) (Release, []byte, error) {
	if !Available() {
		return Release{}, nil, errors.New("this build has no update address")
	}
	ctx, cancel := context.WithTimeout(ctx, readLimit)
	defer cancel()
	response, err := get(ctx, Address)
	if err != nil {
		return Release{}, nil, err
	}
	defer response.Body.Close()
	content, err := io.ReadAll(io.LimitReader(response.Body, mostDescription))
	if err != nil {
		return Release{}, nil, err
	}
	release, err := Verify(content)
	return release, content, err
}

// Newer compares versions as numbers, so 0.10 is newer than 0.9.
func Newer(candidate, current string) bool {
	a, b := strings.Split(candidate, "."), strings.Split(current, ".")
	for i := range max(len(a), len(b)) {
		x, y := part(a, i), part(b, i)
		if x != y {
			return x > y
		}
	}
	return false
}

func part(version []string, i int) int {
	if i >= len(version) {
		return 0
	}
	number, _ := strconv.Atoi(version[i])
	return number
}

// Download downloads the file for this system into a folder and checks its sum.
func Download(ctx context.Context, release Release, directory string, progress func(percent int)) (string, error) {
	file, known := release.Files[runtime.GOOS]
	if !known || file.Size <= 0 || file.Size > mostProgram {
		return "", errors.New("this release has no file for this system")
	}
	ctx, cancel := context.WithTimeout(ctx, loadLimit)
	defer cancel()
	response, err := get(ctx, file.URL)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	path := filepath.Join(directory, "update")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	target, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o700)
	if err != nil {
		return "", err
	}
	done := int64(0)
	reader := io.TeeReader(io.LimitReader(response.Body, file.Size+1), counter(func(count int) {
		done += int64(count)
		progress(int(100 * done / file.Size))
	}))
	err = Copy(target, reader, file)
	if err = errors.Join(err, target.Close()); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

type counter func(int)

func (c counter) Write(data []byte) (int, error) { c(len(data)); return len(data), nil }

// Copy copies a file and reports an error if the size or sum doesn't match.
func Copy(target io.Writer, source io.Reader, file File) error {
	digest := sha256.New()
	size, err := io.Copy(io.MultiWriter(target, digest), source)
	if err != nil {
		return err
	}
	if size != file.Size || !strings.EqualFold(hex.EncodeToString(digest.Sum(nil)), file.SHA256) {
		return errors.New("the downloaded file differs from the signed one, so Blackbox won't use it")
	}
	return nil
}
