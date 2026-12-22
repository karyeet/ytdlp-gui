"""Validate public build outputs before artifact upload. Never print matched data."""
import re
import stat
import sys
import tarfile
import zipfile
from pathlib import Path

PACKAGES = {
    "ytdlp-gui-windows-amd64.zip",
    "ytdlp-gui-linux-amd64.tar.gz",
    "ytdlp-gui-macos-arm64.tar.gz",
    "ytdlp-gui-macos-amd64.tar.gz",
}
SOURCES = {"ffmpeg-9.1.tar.xz", "lame_3.100.orig.tar.gz", "yt-dlp.tar.gz",
           "fetch.sh", "media.sh"}
CREDENTIAL = re.compile(
    rb"gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{50,}|"
    rb"-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP |ENCRYPTED )?PRIVATE KEY(?: BLOCK)?-----"
    rb"[\r\n]+(?:[A-Za-z-]+: [^\r\n]{1,128}[\r\n]+){0,4}[A-Za-z0-9+/]{32,}|"
    rb"(?:AKIA|ASIA)[A-Z0-9]{16}|"
    rb"(?i:authorization:\s*(?:bearer|basic)\s+[a-z0-9._+/=-]{20,})|"
    rb"[?&](?:sig|X-Amz-Signature)=[A-Za-z0-9%+/=-]{20,}"
)


def require(ok):
    if not ok:
        raise SystemExit("Upload blocked by artifact policy")


def scan(stream):
    tail = b""
    while chunk := stream.read(1024 * 1024):
        data = tail + chunk
        require(not CREDENTIAL.search(data))
        tail = data[-1024:]


def audit(archive):
    require(archive.is_file() and not archive.is_symlink())
    if archive.name == "ytdlp-gui-tool-sources.tar.gz":
        allowed = SOURCES
    else:
        require(archive.name in PACKAGES)
        ext = ".exe" if archive.suffix == ".zip" else ""
        allowed = {"ytdlp-gui" + ext, "NOTICE.txt", "SHA2-256SUMS", "SHA2-256SUMS.sig"}
        allowed.update("tools/" + tool + ext for tool in ("yt-dlp", "deno", "ffmpeg", "ffprobe"))
        allowed.update("licenses/" + name + ".txt" for name in
                       ("Deno", "FFmpeg", "LAME", "LAME-notice", "yt-dlp", "yt-dlp-GPLv3"))

    if archive.suffix == ".zip":
        with zipfile.ZipFile(archive) as z:
            for item in z.infolist():
                require(item.filename in allowed and not stat.S_ISLNK(item.external_attr >> 16))
                with z.open(item) as stream:
                    scan(stream)
    else:
        with tarfile.open(archive, "r:gz") as tar:
            for item in tar:
                require(item.isfile() and item.name in allowed)
                with tar.extractfile(item) as stream:
                    scan(stream)


def main(path):
    if path.name == "coverage.out":
        require(not path.is_symlink() and path.is_file())
        with path.open() as profile:
            require(next(profile, "").strip() in ("mode: set", "mode: count", "mode: atomic"))
            for line in profile:
                require(re.fullmatch(r"github\.com/karyeet/ytdlp-gui/[\w/.-]+\.go:\d+\.\d+,\d+\.\d+ \d+ \d+", line.strip()))
        with path.open("rb") as stream:
            scan(stream)
        return
    require(path.is_dir() and not path.is_symlink() and any(path.iterdir()))
    for artifact in path.iterdir():
        audit(artifact)


if __name__ == "__main__":
    try:
        main(Path(sys.argv[1]))
    except Exception:
        sys.exit("Unable to validate artifact, refusing upload")
