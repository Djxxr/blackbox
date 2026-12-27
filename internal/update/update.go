// Package update sprawdza, czy jest nowsza wersja, pobiera ją i sprawdza podpis. Nic nie dzieje się bez kliknięcia.
//
// Adres i klucz publiczny wpisuje się przy budowaniu wydania (patrz tools/release). Kompilacja bez nich nie łączy się nigdzie.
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
	"runtime"
	"strconv"
	"strings"
	"time"
)

var (
	Address string // https, plik z podpisanym opisem wydania
	Key     string // klucz publiczny ed25519, base64
)

const (
	mostDescription = 64 << 10
	mostProgram     = 200 << 20
	readLimit       = 20 * time.Second
	loadLimit       = 15 * time.Minute
)

// Release opisuje jedno wydanie.
type Release struct {
	Version string          `json:"version"`
	Notes   []string        `json:"notes"`
	English []string        `json:"english"`
	Files   map[string]File `json:"files"` // klucz to system, np. windows
}

type File struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Signed to opis razem z podpisem. Treść jest tekstem, żeby podpis dotyczył dokładnie tych bajtów.
type Signed struct {
	Release   string `json:"release"`
	Signature string `json:"signature"`
}

func Available() bool { return Address != "" && Key != "" }

// Sign podpisuje opis wydania.
func Sign(release Release, key ed25519.PrivateKey) ([]byte, error) {
	content, err := json.Marshal(release)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(Signed{string(content), base64.StdEncoding.EncodeToString(ed25519.Sign(key, content))}, "", "  ")
}

// Verify sprawdza podpis i dopiero wtedy czyta treść.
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
	request.Header.Set("User-Agent", "Blackbox") // bez wersji i systemu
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

// Check pyta o najnowsze wydanie. Zwraca też surowy opis, bo przy instalacji podpis sprawdza się jeszcze raz.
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

// Newer porównuje wersje liczbami, więc 0.10 jest nowsze niż 0.9.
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

// Download pobiera plik dla tego systemu do katalogu i sprawdza jego sumę.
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

// Copy przepisuje plik i zgłasza błąd, jeśli rozmiar albo suma się nie zgadza.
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
