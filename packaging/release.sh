#!/bin/sh
# Przygotowuje wydanie w dist/release. Niczego nie wysyła.
#   packaging/release.sh WERSJA STRONA_PROJEKTU ADRES_PLIKÓW [KLUCZ_PRYWATNY ADRES_OPISU]
# Z kluczem robi też podpisany release.json, a program dostaje adres i klucz publiczny, więc umie sprawdzać nowe wersje.
set -eu
cd "$(dirname "$0")/.."
version=$1 home=$2 url=$3 key=${4:-} address=${5:-}
grep -q "\"$version\"" main.go || { echo "w main.go jest inna wersja" >&2; exit 1; }
out=dist/release
rm -rf "$out"
mkdir -p "$out/winget" "$out/aur"
extra=""
if [ -n "$key" ]; then
	extra="-X blackbox/internal/update.Address=$address -X blackbox/internal/update.Key=$(cat "$key.pub")"
fi
BLACKBOX_LDFLAGS="$extra" ./build.sh "$out"
tar --exclude=./dist --exclude=./.git "--exclude=*.key" "--exclude=*.key.pub" --transform "s,^\.,blackbox-$version," -czf "$out/blackbox-$version-source.tar.gz" .
sum() { sha256sum "$1" | cut -d' ' -f1; }
fill() {
	sed -e "s|@VERSION@|$version|g" -e "s|@HOME@|$home|g" -e "s|@URL@|$url|g" \
		-e "s|@SHA256_WINDOWS@|$(sum "$out/blackbox.exe" | tr a-f A-F)|g" -e "s|@SHA256_SOURCE@|$(sum "$out/blackbox-$version-source.tar.gz")|g" "$1" >"$2"
}
for file in packaging/winget/*.yaml; do fill "$file" "$out/winget/$(basename "$file")"; done
fill packaging/aur/PKGBUILD "$out/aur/PKGBUILD"
if [ -n "$key" ]; then
	go run ./tools/release sign "$key" "$version" "$url" "$out/blackbox.exe" "$out/blackbox" packaging/news.json >"$out/release.json"
fi
(cd "$out" && sha256sum blackbox blackbox.exe blackbox-*.tar.gz >SHA256SUMS)
echo "gotowe: $out"
