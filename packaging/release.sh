#!/bin/sh
# Prepares a release in dist/release. Sends nothing.
#   packaging/release.sh VERSION PROJECT_PAGE FILES_ADDRESS [PRIVATE_KEY DESCRIPTION_ADDRESS]
# With a key it also makes a signed release.json, and the program gets the address and public key, so it can check for new versions.
set -eu
cd "$(dirname "$0")/.."
version=$1 home=$2 url=$3 key=${4:-} address=${5:-}
grep -q "\"$version\"" main.go || { echo "main.go has a different version" >&2; exit 1; }
out=dist/release
rm -rf "$out"
mkdir -p "$out/winget" "$out/aur"
extra=""
# The window links to the exact difference in the code, so a release has to come from a clean commit.
[ -z "$(git status --porcelain)" ] || { echo "commit the changes first" >&2; exit 1; }
commit=$(git rev-parse HEAD)
if [ -n "$key" ]; then
	extra="-X blackbox/internal/update.Address=$address -X blackbox/internal/update.Key=$(cat "$key.pub") -X blackbox/internal/update.Home=$home -X blackbox/internal/update.Commit=$commit"
fi
BLACKBOX_LDFLAGS="$extra" ./build.sh "$out"
packaging/appimage.sh "$out/blackbox" "$out/Blackbox.AppImage"
tar --exclude=./dist --exclude=./.git "--exclude=*.key" "--exclude=*.key.pub" --transform "s,^\.,blackbox-$version," -czf "$out/blackbox-$version-source.tar.gz" .
sum() { sha256sum "$1" | cut -d' ' -f1; }
fill() {
	sed -e "s|@VERSION@|$version|g" -e "s|@HOME@|$home|g" -e "s|@URL@|$url|g" \
		-e "s|@SHA256_WINDOWS@|$(sum "$out/blackbox.exe" | tr a-f A-F)|g" -e "s|@SHA256_SOURCE@|$(sum "$out/blackbox-$version-source.tar.gz")|g" "$1" >"$2"
}
for file in packaging/winget/*.yaml; do fill "$file" "$out/winget/$(basename "$file")"; done
fill packaging/aur/PKGBUILD "$out/aur/PKGBUILD"
if [ -n "$key" ]; then
	go run ./tools/release sign "$key" "$version" "$url" "$out/blackbox.exe" "$out/blackbox" packaging/news.json "$commit" >"$out/release.json"
fi
(cd "$out" && sha256sum blackbox blackbox.exe Blackbox.AppImage blackbox-*.tar.gz >SHA256SUMS)
echo "done: $out"
