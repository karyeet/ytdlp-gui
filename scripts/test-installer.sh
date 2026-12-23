#!/usr/bin/env bash
# Install into an isolated user profile, never the runner's real home.
set -euo pipefail
[[ $EUID != 0 ]]
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export HOME="$work/Test User"
export XDG_DATA_HOME="$HOME/.local/share"
installer=dist/ytdlp-gui-linux-amd64.run
app="$XDG_DATA_HOME/ytdlp-gui"
launcher="$HOME/.local/bin/ytdlp-gui"
desktop="$XDG_DATA_HOME/applications/com.github.karyeet.ytdlp-gui.desktop"

reject() {
  if "$@"; then echo 'Installer should have refused this operation' >&2; exit 1; fi
}

head -c 16000 "$installer" > "$work/broken.run"
reject bash "$work/broken.run"
[[ ! -e $app && ! -e $launcher ]]

mkdir -p "$HOME/.local/bin"
echo keep > "$launcher"
reject bash "$installer"
[[ $(cat "$launcher") == keep && ! -e $app ]]
rm "$launcher"

mkdir -p "$app"
echo keep > "$app/uninstall.sh"
echo keep > "$app/ytdlp-gui"
reject bash "$installer" --uninstall
reject bash "$installer"
[[ $(cat "$app/ytdlp-gui") == keep ]]
rm "$app/uninstall.sh" "$app/ytdlp-gui"
rmdir "$app"

bash "$installer"
[[ -x $launcher && $launcher -ef $app/ytdlp-gui && -x $app/uninstall.sh ]]
grep -Fxq "Exec=\"$app/ytdlp-gui\"" "$desktop"
while IFS= read -r file; do cmp "bundle/$file" "$app/$file"; done < <(tar tzf dist/ytdlp-gui-linux-amd64.tar.gz)
"$app/tools/ffmpeg" -version >/dev/null

echo keep > "$app/unrelated.txt"
bash "$installer"
[[ $(cat "$app/unrelated.txt") == keep ]]
"$app/uninstall.sh"
[[ ! -e $desktop && ! -L $launcher && ! -e $app/ytdlp-gui && ! -e $app/tools ]]
[[ $(cat "$app/unrelated.txt") == keep ]]
rm "$app/unrelated.txt"
rmdir "$app"

unset XDG_DATA_HOME
bash "$installer"
ln -sfn "$HOME/.local/bin/other" "$launcher"
bash "$installer" --uninstall
[[ $(readlink "$launcher") == "$HOME/.local/bin/other" ]]
rm "$launcher"
[[ ! -e $app && ! -L $launcher && ! -e $desktop ]]
echo 'Per-user installation, reinstall and uninstall passed.'
