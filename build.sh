#!/bin/sh
# Buduje program na oba systemy, domyślnie do katalogu dist. Wystarczy Go, nic więcej nie trzeba pobierać.
set -eu
cd "$(dirname "$0")"
target=${1:-dist}
flags="-s -w ${BLACKBOX_LDFLAGS:-}"
export CGO_ENABLED=0
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$flags -H windowsgui" -o "$target/blackbox.exe" .
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$flags" -o "$target/blackbox" .
