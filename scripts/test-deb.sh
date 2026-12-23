#!/usr/bin/env bash
# Run only in the isolated build stage with networking disabled.
set -euo pipefail
[[ $EUID == 0 && ${INSTALLER_TEST_CONTAINER:-} == 1 ]] || exit 1
out=${1:-dist}
deb="$out/ytdlp-gui-linux-amd64.deb"
[[ $(dpkg-deb -f "$deb" Package) == ytdlp-gui ]]
[[ $(dpkg-deb -f "$deb" Architecture) == amd64 ]]
expected=0.0.0~dev
if [[ ${VERSION:-dev} != dev ]]; then expected=${VERSION#v}; fi
[[ $(dpkg-deb -f "$deb" Version) == "$expected" ]]
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
dpkg-deb -e "$deb" "$work/control"
[[ $(ls -A "$work/control") == control ]]
tar -xzf "$out/ytdlp-gui-linux-amd64.tar.gz" -C "$work"
app=/usr/lib/ytdlp-gui
desktop=/usr/share/applications/com.github.karyeet.ytdlp-gui.desktop
[[ ! -e $app && ! -e /usr/bin/ytdlp-gui && ! -e $desktop ]]

check_installed() {
  [[ $(dpkg-query -W -f='${Status}' ytdlp-gui) == 'install ok installed' ]]
  [[ -x /usr/bin/ytdlp-gui && /usr/bin/ytdlp-gui -ef $app/ytdlp-gui ]]
  grep -Fxq 'Exec=/usr/bin/ytdlp-gui' "$desktop"
  while IFS= read -r file; do cmp "$work/$file" "$app/$file"; done < <(tar tzf "$out/ytdlp-gui-linux-amd64.tar.gz")
  for tool in yt-dlp ffmpeg ffprobe deno; do [[ -x $app/tools/$tool ]]; done
}
check_removed() {
  [[ ! -L /usr/bin/ytdlp-gui && ! -e $app && ! -e $desktop ]]
}

apt-get -y --no-install-recommends install "$(realpath "$deb")"
check_installed
apt-get -y remove ytdlp-gui
check_removed
dpkg -i "$deb"
check_installed
dpkg -r ytdlp-gui
check_removed
echo 'APT and dpkg install/remove checks passed.'
