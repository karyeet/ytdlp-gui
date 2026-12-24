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
  file="$name$ext"; if [[ "$file" == yt-dlp.exe ]]; then file=yt-dlp.zip; fi
  if command -v sha256sum >/dev/null; then sha256sum "$file"; else shasum -a 256 "$file"; fi
done | cut -d' ' -f1 | paste -sd, -)
# Confirm the shipped GUI has these exact tool hashes baked in.
LC_ALL=C grep -aFq "$BUNDLE_HASHES" "$root/ytdlp-gui$ext"
tags=integration
if [[ $(uname -s) != Darwin ]]; then
  export CGO_ENABLED=0
  tags=ci,integration
fi
go test -count=1 -tags "$tags" -run '^TestStarterSignature$' -v ./...
bash scripts/smoke.sh "$root/tools" "$ext"
go test -count=1 -tags "$tags" -run '^(TestLocalDownload|TestSandboxAudio|TestEmbeddedSubtitles|TestSandboxStartup|TestDesktop.*)$' -v ./...
if [[ ${LIVE_YOUTUBE:-0} == 1 ]]; then
  go test -count=1 -tags "$tags" -timeout 5m -run '^TestLiveYouTube$' -v ./internal/desktop
fi
