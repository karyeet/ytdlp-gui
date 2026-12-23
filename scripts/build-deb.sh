#!/usr/bin/env bash
# Reuse the exact portable archive. No maintainer scripts or system changes.
set -euo pipefail
umask 022
out=${1:-dist}
version=${VERSION:-dev}
if [[ $version == dev ]]; then
  version=0.0.0~dev
elif [[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  version=${version#v}
else
  echo "Invalid release version" >&2
  exit 1
fi
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
app="$root/usr/lib/ytdlp-gui"
mkdir -p "$root/DEBIAN" "$root/usr/bin" "$app" "$root/usr/share/applications"
chmod 755 "$root"
tar -xzf "$out/ytdlp-gui-linux-amd64.tar.gz" -C "$app" --no-same-owner
ln -s ../lib/ytdlp-gui/ytdlp-gui "$root/usr/bin/ytdlp-gui"
cat > "$root/usr/share/applications/com.github.karyeet.ytdlp-gui.desktop" <<'EOF'
[Desktop Entry]
Type=Application
Name=yt-dlp GUI
Exec=/usr/bin/ytdlp-gui
Icon=folder-download
Terminal=false
Categories=AudioVideo;Network;
EOF
cat > "$root/DEBIAN/control" <<EOF
Package: ytdlp-gui
Version: $version
Section: video
Priority: optional
Architecture: amd64
Maintainer: karyeet <28524112+karyeet@users.noreply.github.com>
Homepage: https://github.com/karyeet/ytdlp-gui
Installed-Size: $(du -sk "$root/usr" | cut -f1)
Depends: ca-certificates, libc6 (>= 2.35), libgcc-s1, libgl1, libwayland-client0, libx11-6, libxcursor1, libxi6, libxinerama1, libxrandr2, libxkbcommon0, zlib1g
Description: Desktop video and audio downloader using yt-dlp
 Includes yt-dlp, FFmpeg, ffprobe and Deno. Downloads run in a
 filesystem sandbox and require Landlock ABI 3 or newer.
EOF
dpkg-deb --root-owner-group -Zgzip -z5 --build "$root" "$out/ytdlp-gui-linux-amd64.deb"
