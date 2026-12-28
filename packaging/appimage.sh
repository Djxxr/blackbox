#!/bin/sh
# packaging/appimage.sh PROGRAM TARGET
set -eu
cd "$(dirname "$0")/.."
runtime_url=https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-x86_64
runtime_sum=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
root=$work/root
install -Dm755 "$1" "$root/usr/bin/blackbox"
ln -s usr/bin/blackbox "$root/AppRun"
sed -e 's/^Exec=.*/Exec=blackbox/' -e 's/^Icon=.*/Icon=blackbox/' packaging/aur/blackbox-pc.desktop >"$root/blackbox.desktop"
install -Dm644 assets/icon.png "$root/.DirIcon"
install -Dm644 assets/icon.png "$root/blackbox.png"
install -Dm644 assets/icon.png "$root/usr/share/icons/hicolor/256x256/apps/blackbox.png"
install -Dm644 assets/icon.svg "$root/usr/share/icons/hicolor/scalable/apps/blackbox.svg"
curl -fsSL -o "$work/runtime" "$runtime_url"
echo "$runtime_sum  $work/runtime" | sha256sum -c --quiet
time=$(git log -1 --format=%ct)
mksquashfs "$root" "$work/files" -root-owned -noappend -no-progress -quiet -comp zstd -mkfs-time "$time" -all-time "$time" >/dev/null
cat "$work/runtime" "$work/files" >"$2"
chmod 755 "$2"
