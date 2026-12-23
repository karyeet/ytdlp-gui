#!/usr/bin/env bash
# Run as an unprivileged user in the offline Docker build.
set -euo pipefail
[[ $EUID != 0 ]]
out=$(realpath "$1")
setup=$out/ytdlp-gui-linux-amd64.run
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export HOME="$work/Home with spaces" XDG_DATA_HOME="$work/User data"
export XDG_CONFIG_HOME="$work/config" XDG_CACHE_HOME="$work/cache"
app="$HOME/.local/lib/ytdlp-gui"
command="$HOME/.local/bin/ytdlp-gui"
id=com.github.karyeet.ytdlp-gui
desktop="$XDG_DATA_HOME/applications/$id.desktop"
mkdir -p "$HOME/Downloads" "$work/portable"
echo keep > "$HOME/Downloads/movie.mp4"
tar xzf "$out/ytdlp-gui-linux-amd64.tar.gz" -C "$work/portable"

if HOME="$work/unsafe%F" bash "$setup"; then exit 1; fi
bash "$setup"
[[ -x $command && $command -ef $app/ytdlp-gui && -x $app/uninstall ]]
[[ -f "$work/portable/portable.flag" && ! -e "$app/portable.flag" ]]
grep -Fxq "Exec=\"$app/ytdlp-gui\"" "$desktop"
while IFS= read -r file; do
  [[ $file == portable.flag ]] && continue
  cmp "$work/portable/$file" "$app/$file"
done < <(tar tzf "$out/ytdlp-gui-linux-amd64.tar.gz")
mkdir -p "$XDG_CONFIG_HOME/fyne/$id" "$XDG_CACHE_HOME/fyne/$id" "$XDG_CACHE_HOME/ytdlp-gui/updates"
partial="$XDG_CACHE_HOME/ytdlp-gui/partials/0123456789abcdef0123456789abcdef"
mkdir -p "$XDG_CONFIG_HOME/ytdlp-gui" "$partial"
touch "$XDG_CONFIG_HOME/ytdlp-gui"/queue.{json,lock} "$partial/movie.mp4.part"
touch "$XDG_CONFIG_HOME/fyne/$id/preferences.json" "$XDG_CACHE_HOME/fyne/$id/icon.png"
touch "$XDG_CACHE_HOME/ytdlp-gui/updates/current.json" "$XDG_CACHE_HOME/ytdlp-gui/updates/$(printf '%064d' 1)"
"$app/uninstall"
[[ ! -e $HOME/.local && ! -e $XDG_DATA_HOME/applications ]]
[[ ! -e $app && ! -L $command && ! -L $desktop && ! -e $desktop ]]
[[ ! -e $XDG_CONFIG_HOME/ytdlp-gui ]]
[[ ! -e $XDG_CONFIG_HOME/fyne && ! -e $XDG_CACHE_HOME/fyne && ! -e $XDG_CACHE_HOME/ytdlp-gui ]]
[[ $(cat "$HOME/Downloads/movie.mp4") == keep ]]

# Refuse to replace existing launchers. Preserve user data even inside the install tree.
mkdir -p "$(dirname "$command")"
echo keep > "$command"
if bash "$setup"; then exit 1; fi
[[ $(cat "$command") == keep && ! -e $app ]]
rm "$command"
bash "$setup"
echo keep > "$app/music.mp3"
rm "$desktop"
echo keep > "$desktop"
"$app/uninstall"
[[ -d $HOME/.local/bin ]]
[[ $(cat "$app/music.mp3") == keep && $(cat "$desktop") == keep && ! -e $app/ytdlp-gui ]]
echo 'Per-user Linux installation and cleanup passed.'
