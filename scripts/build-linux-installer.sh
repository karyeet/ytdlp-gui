#!/usr/bin/env bash
# Wrap the tested portable files and the per-user uninstaller in a Bash installer.
set -euo pipefail
out=$1
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
mkdir "$work/app"
tar -xzf "$out/ytdlp-gui-linux-amd64.tar.gz" --exclude=portable.flag -C "$work/app"
CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags '-s -w' -o "$work/app/cleanup" ./cmd/cleanup
install -m 755 scripts/uninstall-linux.sh "$work/app/uninstall"
tar -czf "$work/payload" -C "$work/app" .
digest=$(sha256sum "$work/payload" | cut -d' ' -f1)
setup="$out/ytdlp-gui-linux-amd64.run"
sed "s/@DIGEST@/$digest/" scripts/install-linux.sh > "$setup"
cat "$work/payload" >> "$setup"
chmod 755 "$setup"
