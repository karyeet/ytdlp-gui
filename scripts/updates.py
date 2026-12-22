"""Scheduled check for upstream versions outside Dependabot's ecosystems."""
import json
import pathlib
import re
import urllib.request


def read(url):
    with urllib.request.urlopen(url, timeout=30) as response:
        return response.read(8 << 20).decode()


pins = pathlib.Path("scripts/fetch.sh").read_text()
outdated = []
for name, repo in (("deno", "denoland/deno"), ("yt", "yt-dlp/yt-dlp")):
    tag = json.loads(read(f"https://api.github.com/repos/{repo}/releases/latest"))["tag_name"]
    if not re.fullmatch(r"v?[0-9.]+", tag) or f"{name}={tag}\n" not in pins:
        outdated.append(repo)

listing = read("https://ffmpeg.org/releases/")
versions = re.findall(r'href="ffmpeg-(\d+\.\d+(?:\.\d+)?)\.tar\.xz"', listing)
latest = max(versions, key=lambda version: tuple(map(int, version.split("."))))
if f"/ffmpeg-{latest}.tar.xz " not in pins:
    outdated.append("FFmpeg")

listing = read("https://deb.debian.org/debian/pool/main/l/lame/")
archives = re.findall(r'href="(lame_[\d.]+\.orig\.tar\.gz)"', listing)
if not archives or any("/" + archive + " " not in pins for archive in archives):
    outdated.append("LAME")

if outdated:
    raise SystemExit("Review newer upstream releases and signatures for " + ", ".join(outdated))
print("Bundled release versions are current")
