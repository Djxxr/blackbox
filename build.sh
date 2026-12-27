#!/bin/sh
# Builds the program for both systems, by default into dist. Go is enough, nothing else has to be downloaded.
set -eu
cd "$(dirname "$0")"
target=${1:-dist}
flags="-s -w ${BLACKBOX_LDFLAGS:-}"
export CGO_ENABLED=0
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$flags -H windowsgui" -o "$target/blackbox.exe" .
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$flags" -o "$target/blackbox" .
