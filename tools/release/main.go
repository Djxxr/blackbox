// A tool for the publisher. Neither an ordinary user nor an ordinary build needs it.
//
//	go run ./tools/release key FOLDER              makes a pair of keys; the private one must never get into the repository
//	go run ./tools/release sign KEY VERSION ADDRESS WINDOWS LINUX NEWS.json COMMIT > release.json
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"blackbox/internal/update"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	switch {
	case len(arguments) == 2 && arguments[0] == "key":
		public, private, err := ed25519.GenerateKey(nil)
		if err != nil {
			return err
		}
		path := filepath.Join(arguments[1], "blackbox-release.key")
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		defer file.Close()
		fmt.Printf("Private key: %s\nPublic key, for building a release: %s\n", path, base64.StdEncoding.EncodeToString(public))
		_, err = file.WriteString(base64.StdEncoding.EncodeToString(private))
		return errors.Join(err, os.WriteFile(path+".pub", []byte(base64.StdEncoding.EncodeToString(public)), 0o644))
	case len(arguments) == 8 && arguments[0] == "sign":
		text, err := os.ReadFile(arguments[1])
		if err != nil {
			return err
		}
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
		if err != nil || len(key) != ed25519.PrivateKeySize {
			return fmt.Errorf("this is not a private key")
		}
		release := update.Release{Version: arguments[2], Commit: arguments[7], Files: map[string]update.File{}}
		for i, system := range []string{"windows", "linux"} {
			content, err := os.ReadFile(arguments[4+i])
			if err != nil {
				return err
			}
			sum := sha256.Sum256(content)
			release.Files[system] = update.File{URL: strings.TrimSuffix(arguments[3], "/") + "/" + filepath.Base(arguments[4+i]), Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}
		}
		news, err := os.ReadFile(arguments[6])
		if err != nil {
			return err
		}
		if err := json.Unmarshal(news, &release); err != nil || release.Version != arguments[2] || len(release.News["en"]) == 0 {
			return fmt.Errorf("%s: no notes for version %s", arguments[6], arguments[2])
		}
		signed, err := update.Sign(release, key)
		if err == nil {
			fmt.Println(string(signed))
		}
		return err
	}
	return fmt.Errorf("usage: key FOLDER or sign KEY VERSION ADDRESS WINDOWS LINUX NEWS.json COMMIT")
}
