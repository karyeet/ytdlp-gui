#!/usr/bin/env bash
# Run from the Go source directory after media.sh and fetch.sh.
set -euo pipefail
target=$1
bundle=$2
out=$3
ext=
flags="-s -w -X main.version=${VERSION:-dev} -X main.repository=${REPOSITORY:-karyeet/ytdlp-gui}"
case "$target" in
  windows-amd64)
    export GOARCH=amd64 GOOS=windows CC=x86_64-w64-mingw32-gcc
    flags="$flags -H=windowsgui"
    ext=.exe ;;
  linux-amd64) export GOARCH=amd64 GOOS=linux ;;
  macos-*) test "$target" = "macos-$(go env GOARCH)" ;;
  *) exit 1 ;;
esac
dl=yt-dlp; if [[ -n "$ext" ]]; then dl=yt-dlp.zip; fi
hashes=$(cd "$bundle/tools" && shasum -a 256 "$dl" "deno$ext" "ffmpeg$ext" "ffprobe$ext" | cut -d' ' -f1 | paste -sd, -)
CGO_ENABLED=1 go build -trimpath -mod=readonly -ldflags "$flags -X main.packagedHashes=$hashes" -o "$bundle/ytdlp-gui$ext" .
mkdir -p "$out"
cp scripts/NOTICE.txt "$bundle/"
cd "$bundle"
echo 'Keep this file beside the application to use local data and downloads.' > portable.flag
files=("ytdlp-gui$ext" portable.flag NOTICE.txt SHA2-256SUMS SHA2-256SUMS.sig
       "tools/$dl" "tools/deno$ext" "tools/ffmpeg$ext" "tools/ffprobe$ext"
       licenses/{Deno,FFmpeg,LAME,LAME-notice,yt-dlp,yt-dlp-GPLv3}.txt)
for file in "${files[@]}"; do
  [[ -f "$file" && ! -L "$file" ]] || exit 1
done
if [[ -n "$ext" ]]; then
  zip -q "$out/ytdlp-gui-$target.zip" "${files[@]}"
else
  COPYFILE_DISABLE=1 tar -czf "$out/ytdlp-gui-$target.tar.gz" "${files[@]}"
fi
