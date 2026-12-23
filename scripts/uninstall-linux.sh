#!/usr/bin/env bash
set -euo pipefail
if [[ $EUID == 0 ]]; then echo "Run without sudo." >&2; exit 1; fi
app="$HOME/.local/lib/ytdlp-gui"
data=${XDG_DATA_HOME:-"$HOME/.local/share"}
[[ $HOME == /* && $data == /* && ! -L $app && "$0" -ef "$app/uninstall" ]]
cd "$app"
[[ ! -L tools && ! -L licenses && ! -L cleanup ]]
./cleanup --uninstall

remove_link() {
  if [[ -L $1 && $(readlink -- "$1") == "$2" ]]; then rm -- "$1"; fi
}
remove_link "$HOME/.local/bin/ytdlp-gui" "$app/ytdlp-gui"
remove_link "$data/applications/com.github.karyeet.ytdlp-gui.desktop" "$app/launcher.desktop"

# Keep any user files, even when stored inside the installation directory.
rm -f -- ytdlp-gui NOTICE.txt SHA2-256SUMS SHA2-256SUMS.sig launcher.desktop \
  tools/{yt-dlp,deno,ffmpeg,ffprobe} licenses/{Deno,FFmpeg,LAME,LAME-notice,yt-dlp,yt-dlp-GPLv3}.txt
dirs=("$data/applications" "$data" "$HOME/.local/bin" "$HOME/.local/lib" "$HOME/.local")
mapfile -t created < created-dirs
rm -f -- cleanup uninstall created-dirs
for dir in tools licenses "$app"; do
  if [[ -d $dir ]]; then rmdir --ignore-fail-on-non-empty -- "$dir"; fi
done
for i in "${created[@]}"; do
  if [[ $i =~ ^[0-4]$ && -d ${dirs[i]} && ! -L ${dirs[i]} ]]; then
    rmdir --ignore-fail-on-non-empty -- "${dirs[i]}"
  fi
done
echo 'Uninstalled yt-dlp GUI.'
