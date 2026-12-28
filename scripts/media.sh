#!/usr/bin/env bash
# Build only the command-line tools, local container operations, audio and text subtitles.
set -euo pipefail
target=$1
src=$2
dest=$3
jobs=${JOBS:-4}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -xzf "$src/lame_3.100.orig.tar.gz" -C "$work"
tar -xf "$src/ffmpeg-9.1.tar.xz" -C "$work"
ext=
host=
cross=
case $target in
  windows-amd64)
    ext=.exe
    host=--host=x86_64-w64-mingw32
    cross="--target-os=mingw32 --arch=x86_64 --cross-prefix=x86_64-w64-mingw32- --enable-cross-compile"
    ;;
  macos-arm64) host=--build=aarch64-apple-darwin ;;
  macos-amd64|linux-amd64) ;;
  *) exit 1 ;;
esac
cd "$work/lame-3.100"
CFLAGS="-Os -fno-common -Wno-error=implicit-function-declaration -Wno-error=incompatible-pointer-types" \
  ./configure $host --prefix="$work/local" --disable-shared --disable-decoder --disable-frontend --disable-nasm
make -j"$jobs" install
cd "$work/ffmpeg-9.1"
./configure $cross --disable-everything --disable-autodetect --disable-doc \
  --disable-ffplay --disable-avdevice --disable-network --disable-debug --disable-x86asm \
  --enable-small --enable-libmp3lame --extra-cflags="-I$work/local/include" \
  --extra-ldflags="-L$work/local/lib" --enable-protocol=file,pipe,fd \
  --enable-demuxer=mov,matroska,ogg,mp3,aac,wav,flac,mpegts,mpegps,mpegvideo,avi,flv,webvtt,srt,ass \
  --enable-muxer=mp4,ipod,mov,matroska,webm,mp3,ogg,opus,adts,flac,srt,webvtt \
  --enable-decoder=vp9,aac,aac_latm,mp3,mp3float,vorbis,opus,flac,pcm_s16le,ac3,eac3,alac,webvtt,subrip,srt,ass,ssa,movtext \
  --enable-encoder=aac,libmp3lame,movtext,subrip,srt,webvtt --enable-filter=aresample \
  --enable-parser=mpegvideo,h264,hevc,vp8,vp9,av1,aac,aac_latm,mpegaudio,opus,vorbis,flac \
  --enable-bsf=aac_adtstoasc,extract_extradata,h264_mp4toannexb,hevc_mp4toannexb
make -j"$jobs" ffmpeg"$ext" ffprobe"$ext"
mkdir -p "$dest/tools" "$dest/licenses"
cp "ffmpeg$ext" "ffprobe$ext" "$dest/tools/"
cp COPYING.GPLv3 "$dest/licenses/yt-dlp-GPLv3.txt"
cp COPYING.LGPLv2.1 "$dest/licenses/FFmpeg.txt"
cp "$work/lame-3.100/COPYING" "$dest/licenses/LAME.txt"
cp "$work/lame-3.100/LICENSE" "$dest/licenses/LAME-notice.txt"
