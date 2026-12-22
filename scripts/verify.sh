#!/usr/bin/env bash
set -euo pipefail
root=$1
ext=
if [[ -e "$root/ytdlp-gui.exe" ]]; then ext=.exe; fi
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
govulncheck -mode=binary "$root/ytdlp-gui$ext"
export BUNDLE="$root"
if [[ -n "$ext" ]]; then export BUNDLE="$(cygpath -w "$root")"; fi
export BUNDLE_HASHES
BUNDLE_HASHES=$(cd "$root/tools" && for name in yt-dlp deno ffmpeg ffprobe; do
  if command -v sha256sum >/dev/null; then sha256sum "$name$ext"; else shasum -a 256 "$name$ext"; fi
done | cut -d' ' -f1 | paste -sd, -)
export CGO_ENABLED=0
go test -count=1 -tags ci,integration -run '^TestStarterSignature$' -v ./...
bash scripts/smoke.sh "$root/tools" "$ext"
go test -count=1 -tags ci,integration -run '^TestLocalDownload$' -v ./...
