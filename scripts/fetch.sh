#!/usr/bin/env bash
set -euo pipefail
project=$PWD
target=$1
dest=$2
deno=v2.9.9
yt=2026.12.12
base="https://github.com/yt-dlp/yt-dlp/releases/download/$yt"
fetch() {
  curl --proto '=https' --proto-redir '=https' --fail --silent --show-error --location --retry 3 --max-time 300 "$1" -o "$2"
}
fetch_checked() {
  fetch "$1" "$2"
  printf '%s  %s\n' "$3" "$2" | shasum -a 256 -c -
}
mkdir -p "$dest"
cd "$dest"
fetch_checked "$base/SHA2-256SUMS" SHA2-256SUMS 5c7f6f4e4a3be743b9e3bbf13f46a281e8441b8d921a4c4a55d639c0849b4949
fetch_checked "$base/SHA2-256SUMS.sig" SHA2-256SUMS.sig eb756259fbea358bf5f61b47b812dc03c6f00e9ebc1127f46df57fbe4ba04548
signed_asset() {
  fetch "$base/$1" "$1"
  # Authenticate both the upstream checksum list and this exact file
  # with the GUI's pinned yt-dlp key before packaging or execution.
  local release_dir=$PWD
  (cd "$project" && RELEASE_DIR="$release_dir" RELEASE_ASSET="$1" \
    go test -count=1 -tags integration signature.go release_asset_test.go)
}
if [[ "$target" == sources ]]; then
  fetch_checked https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz ffmpeg-9.1.tar.xz 1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433
  fetch_checked https://deb.debian.org/debian/pool/main/l/lame/lame_3.100.orig.tar.gz lame_3.100.orig.tar.gz ddfe36cab873794038ae2c1210557ad34857a4b6bdc515785d1da9e175b1da1e
  signed_asset yt-dlp.tar.gz
  exit
fi
ext=
case "$target" in
  windows-amd64)
    ext=.exe
    asset=yt-dlp_win.zip
    triple=x86_64-pc-windows-msvc
    digest=efdeb5d780faba02b4af2dddaaae6b360c188f97f0e43774df56e0240b7aeade ;;
  linux-amd64)
    asset=yt-dlp_linux
    triple=x86_64-unknown-linux-gnu
    digest=96d071a7efe3104f3aab665ea4cfd7be8268a9b0e1ecdb4648b0108da91dd909 ;;
  macos-arm64)
    asset=yt-dlp_macos
    triple=aarch64-apple-darwin
    digest=09a92f9c78ae8f6215631156dd5585f038aa81f9e20d185d6f8a7dcfe925e17f ;;
  macos-amd64)
    asset=yt-dlp_macos
    triple=x86_64-apple-darwin
    digest=a9b39ef1fb1839eb3a5c37573f3967ce43be4ea0cc0592cacec7a924b2f9e6cb ;;
  *) exit 1 ;;
esac
mkdir -p tools licenses
fetch_checked "https://github.com/denoland/deno/releases/download/$deno/deno-$triple.zip" deno.zip "$digest"
unzip -p deno.zip "deno$ext" > "tools/deno$ext"
rm deno.zip
fetch_checked "https://raw.githubusercontent.com/denoland/deno/$deno/LICENSE.md" licenses/Deno.txt f62497fffecc0852960c8d3e6934b9db86d16396e9b604072e923892cae3a588
fetch_checked "https://raw.githubusercontent.com/yt-dlp/yt-dlp/$yt/LICENSE" licenses/yt-dlp.txt 7e12e5df4bae12cb21581ba157ced20e1986a0508dd10d0e8a4ab9a4cf94e85c
signed_asset "$asset"
dl=yt-dlp; if [[ -n "$ext" ]]; then dl=yt-dlp.zip; fi
mv "$asset" "tools/$dl"
chmod 755 "tools/deno$ext" "tools/$dl"
