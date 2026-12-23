#!/usr/bin/env bash
# Exercise the actual bundled programs using only generated local media.
set -euo pipefail
tools=$(cd "$1" && pwd)
ext=${2:-}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
"$tools/deno$ext" eval 'if (6 * 7 !== 42) Deno.exit(1)'
if [[ -z "$ext" ]]; then "$tools/yt-dlp" --ignore-config --no-plugin-dirs --version; fi
python=python3
if [[ "$ext" == .exe ]]; then python=python; fi
"$python" - <<'PY'
import wave
with wave.open('sample.wav','wb') as wav:
    wav.setparams((1, 2, 44100, 0, 'NONE', 'NONE'))
    wav.writeframes(bytes(88200))
PY
ffmpeg="$tools/ffmpeg$ext"
ffprobe="$tools/ffprobe$ext"
"$ffmpeg" -v error -i sample.wav -c:a libmp3lame sample.mp3
"$ffmpeg" -v error -i sample.mp3 -c:a aac sample.m4a
"$ffmpeg" -v error -i sample.m4a -i sample.mp3 -map 0:a -map 1:a -c copy merged.mkv
"$ffmpeg" -v error -i merged.mkv -map 0:a:0 -c copy final.mp4
for f in sample.mp3 sample.m4a merged.mkv final.mp4; do
  "$ffprobe" -v error -show_entries stream=codec_name -of csv=p=0 "$f" > streams
  grep -Eq 'aac|mp3' streams
done
