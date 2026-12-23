#!/usr/bin/env bash
set -euo pipefail
archive=dist/ytdlp-gui-linux-amd64.tar.gz
installer=dist/ytdlp-gui-linux-amd64.run
digest=$(sha256sum "$archive" | cut -d' ' -f1)
sed "s/@SHA256@/$digest/" scripts/installer-linux.sh > "$installer"
cat "$archive" >> "$installer"
chmod +x "$installer"
