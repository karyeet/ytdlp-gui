#!/usr/bin/env bash
set -euo pipefail
umask 077
if [[ $EUID == 0 ]]; then echo "Run without sudo." >&2; exit 1; fi
data=${XDG_DATA_HOME:-"$HOME/.local/share"}
# Only place an absolute, safely quoted executable path in the desktop file.
if [[ $data != /* || $HOME != /* || $HOME =~ [[:cntrl:]] || $HOME == *['"$`%\']* ]]; then
  echo 'Unsupported home or data directory.' >&2
  exit 1
fi
app="$HOME/.local/lib/ytdlp-gui"
command="$HOME/.local/bin/ytdlp-gui"
desktop="$data/applications/com.github.karyeet.ytdlp-gui.desktop"
for path in "$app" "$command" "$desktop"; do
  if [[ -e $path || -L $path ]]; then
    echo "Refusing to overwrite $path. Uninstall the previous version first." >&2
    exit 1
  fi
done

# Remember which shared directories were absent. Only prune those on removal.
dirs=("$data/applications" "$data" "$HOME/.local/bin" "$HOME/.local/lib" "$HOME/.local")
created=()
for i in "${!dirs[@]}"; do
  if [[ ! -e ${dirs[i]} ]]; then created+=("$i"); fi
done
mkdir -p "$HOME/.local/lib" "$HOME/.local/bin" "$data/applications"
stage=$(mktemp -d "$HOME/.local/lib/.ytdlp-gui-XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
offset=$(awk '/^__PAYLOAD__$/ { print NR+1; exit }' "$0")
tail -n "+$offset" -- "$0" > "$stage/payload"
[[ $(sha256sum < "$stage/payload" | cut -d' ' -f1) == @DIGEST@ ]] || { echo 'Damaged installer.' >&2; exit 1; }
mkdir "$stage/app"
tar -xzf "$stage/payload" -C "$stage/app" --no-same-owner
printf '%s\n' "${created[@]}" > "$stage/app/created-dirs"
cat > "$stage/app/launcher.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=yt-dlp GUI
Exec="$app/ytdlp-gui"
Icon=folder-download
Terminal=false
Categories=AudioVideo;Network;
EOF
# Publish only after extraction succeeds. Never overwrite an existing launcher.
ln -sT "$app/ytdlp-gui" "$command"
if ! ln -sT "$app/launcher.desktop" "$desktop"; then
  rm -- "$command"
  exit 1
fi
if ! mv -T -- "$stage/app" "$app"; then
  rm -- "$command" "$desktop"
  exit 1
fi
echo "Installed yt-dlp GUI. To remove it, run ~/.local/lib/ytdlp-gui/uninstall"
exit 0
__PAYLOAD__
