#!/usr/bin/env bash
# com.github.karyeet.ytdlp-gui per-user installer v1
# The build appends the portable archive after the marker at the end.
set -euo pipefail
umask 077

die() { echo "$*" >&2; exit 1; }
[[ $EUID != 0 ]] || die 'Run this installer as your own user, without sudo.'
data=${XDG_DATA_HOME:-$HOME/.local/share}
[[ $HOME == /* && $data == /* && $data != *[[:cntrl:]]* ]] || die 'Expected absolute user directories.'
app="$data/ytdlp-gui"
launcher="$HOME/.local/bin/ytdlp-gui"
desktop="$data/applications/com.github.karyeet.ytdlp-gui.desktop"
files=(ytdlp-gui NOTICE.txt SHA2-256SUMS SHA2-256SUMS.sig
       tools/{yt-dlp,deno,ffmpeg,ffprobe}
       licenses/{Deno,FFmpeg,LAME,LAME-notice,yt-dlp,yt-dlp-GPLv3}.txt)
for dir in "$app" "$app/tools" "$app/licenses"; do
  [[ ! -L $dir ]] || die "Refusing to follow a symlink at $dir"
done

managed() {
  [[ -f $app/uninstall.sh && ! -L $app/uninstall.sh ]] &&
    grep -Fxq '# com.github.karyeet.ytdlp-gui per-user installer v1' "$app/uninstall.sh"
}

if [[ ${1:-} == --uninstall || $0 -ef $app/uninstall.sh ]]; then
  managed || die "No installation found at $app"
  if [[ $(readlink -- "$launcher" || :) == "$app/ytdlp-gui" ]]; then rm -- "$launcher"; fi
  if [[ -f $desktop ]] && grep -Fxq 'X-yt-dlp-GUI-Managed=true' "$desktop"; then rm -- "$desktop"; fi
  for file in "${files[@]}" uninstall.sh; do rm -f -- "$app/$file"; done
  rmdir --ignore-fail-on-non-empty "$app/tools" "$app/licenses" "$app" 2>/dev/null || :
  echo 'yt-dlp GUI uninstalled.'
  exit 0
fi

[[ $# == 0 ]] || die "Usage: bash $0 [--uninstall]"
if [[ -e $launcher || -L $launcher ]]; then
  [[ $(readlink -- "$launcher" || :) == "$app/ytdlp-gui" ]] || die "Already exists: $launcher"
fi
if [[ -e $desktop || -L $desktop ]]; then
  [[ -f $desktop ]] && grep -Fxq 'X-yt-dlp-GUI-Managed=true' "$desktop" || die "Already exists: $desktop"
fi
[[ ! -e $app ]] || managed || die "Already exists: $app"

mkdir -p -- "$data"
stage=$(mktemp -d "$data/.ytdlp-XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
line=$(awk '/^__ARCHIVE__$/{print NR+1; exit}' "$0")
tail -n +"$line" -- "$0" > "$stage/archive"
(cd "$stage" && echo '@SHA256@  archive' | sha256sum -c --status -) || die 'Corrupt installer payload.'
tar -xzf "$stage/archive" -C "$stage" --no-same-owner
head -n "$((line-2))" -- "$0" > "$stage/uninstall.sh"
chmod 700 "$stage/uninstall.sh"

# Escape the desktop entry's string and Exec argument quoting layers.
path=$(printf '%s' "$app/ytdlp-gui" | sed 's/["\x60$\\]/\\&/g; s/\\/\\\\/g; s/%/%%/g')
cat > "$stage/launcher.desktop" <<ENTRY
[Desktop Entry]
Type=Application
Name=yt-dlp GUI
Exec="$path"
Icon=folder-download
Terminal=false
Categories=AudioVideo;Network;
X-yt-dlp-GUI-Managed=true
ENTRY

mkdir -p -- "$app/tools" "$app/licenses" "$data/applications" "$HOME/.local/bin"
for file in "${files[@]}" uninstall.sh; do mv -fT -- "$stage/$file" "$app/$file"; done
mv -fT -- "$stage/launcher.desktop" "$desktop"
if [[ ! -L $launcher ]]; then ln -sT -- "$app/ytdlp-gui" "$launcher"; fi
printf 'Installed yt-dlp GUI. Launch from your applications menu or %s\nUninstall with %s\n' "$launcher" "$app/uninstall.sh"
exit 0
__ARCHIVE__
