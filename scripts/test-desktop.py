#!/usr/bin/env python3
"""Run under xvfb-run in an offline, unprivileged Docker test stage."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import time
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Media(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/watch":
            body = (f'<html><head><title>Concert</title></head><body>'
                    f'<video src="http://127.0.0.1:{self.server.server_port}/movie.mp4">'
                    '</video></body></html>').encode()
            kind = "text/html"
        elif self.path == "/movie.mp4":
            body = self.server.media
            kind = "video/mp4"
        else:
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def x(*args):
    return subprocess.check_output(["xdotool", *map(str, args)], timeout=5, text=True).strip()


def wait_for(process, description, read):
    deadline = time.monotonic() + 45
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError(f"app exited during {description}: {process.returncode}")
        result = read()
        if result:
            return result
        time.sleep(0.1)
    raise TimeoutError(description)


def start(folder):
    app = subprocess.Popen([folder / "ytdlp-gui"], cwd=folder.parent)

    def find():
        try:
            return x("search", "--onlyvisible", "--all", "--pid", app.pid, "--name", "^yt-dlp GUI$")
        except subprocess.CalledProcessError:
            return None

    try:
        window = wait_for(app, "opening the native window", find)
        x("windowfocus", "--sync", window)
        time.sleep(0.8)
        return app, window
    except BaseException:
        app.terminate()
        app.wait(timeout=5)
        raise


def click(window, x_pos, y_pos):
    # The real desktop is fixed at 96 DPI with a 900 x 540 content area.
    x("mousemove", "--window", window, x_pos, y_pos, "click", 1)
    time.sleep(0.25)


def exercise(folder, server):
    url = f"http://127.0.0.1:{server.server_port}/watch"
    jobs_file = Path("data/ytdlp-gui/queue.json")

    def saved(count):
        path = folder / jobs_file
        if not path.exists():
            return None
        data = json.loads(path.read_text())
        jobs = data["Jobs"] or []
        for job in jobs:
            if job["State"] == 4:
                raise RuntimeError(job["Status"])
        if len(jobs) == count and all(job["State"] == 2 for job in jobs):
            assert data["Limit"] == 13
            return data
        return None

    app, window = start(folder)
    try:
        click(window, 178, 78)
        x("key", "ctrl+a")
        x("type", "13")
        x("key", "Return")
        click(window, 240, 78)
        click(window, 400, 510)
        x("type", "--delay", 12, url)
        x("key", "Return")
        first = wait_for(app, "saving the original", lambda: saved(1))["Jobs"][0]
        assert first["Retry"] and first["Format"] == "MP4" and not first["Subtitles"]
        original = Path(first["File"])
        assert original.parent == Path("Downloads") and original.suffix == ".mp4"
        assert (folder / original).read_bytes() == server.media
    finally:
        # Abrupt exit after the save tests persistence without a shutdown hook.
        app.terminate()
        app.wait(timeout=5)

    folder = folder.rename(folder.parent / "Moved portable app")
    app, window = start(folder)
    try:
        # Submit the same URL via the real X clipboard and Paste Link button.
        click(window, 400, 510)
        x("type", "--delay", 12, url)
        x("key", "ctrl+a", "ctrl+c")
        click(window, 65, 28)
        second = wait_for(app, "restoring and downloading a copy", lambda: saved(2))["Jobs"][1]
        numbered = original.with_name(original.stem + "-1.mp4")
        assert second["Retry"] and second["File"] == str(numbered)
        assert (folder / numbered).read_bytes() == server.media
        assert not any((folder / "data/ytdlp-gui/partials").iterdir())
        time.sleep(0.4)  # allow the rendered row to catch up with the queue file
        click(window, 873, 236)  # trash on the second row
        click(window, 262, 322)  # opt into permanent deletion
        click(window, 524, 356)  # Delete file
        wait_for(app, "removing only the numbered copy", lambda: saved(1))
        assert not (folder / numbered).exists()
        assert (folder / original).read_bytes() == server.media
        click(window, 829, 78)  # Clear finished
        wait_for(app, "clearing the queue", lambda: saved(0))
        assert (folder / original).read_bytes() == server.media
    finally:
        app.terminate()
        app.wait(timeout=5)


def main():
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    if os.geteuid() == 0 or os.listdir("/sys/class/net") != ["lo"]:
        raise RuntimeError("use an unprivileged container with networking disabled")
    with tempfile.TemporaryDirectory() as tmp:
        home = Path(tmp)
        folder = home / "Portable"
        folder.mkdir()
        subprocess.run(["tar", "xzf", sys.argv[1], "-C", folder], check=True)
        os.environ.update(HOME=tmp, XDG_RUNTIME_DIR=tmp, FYNE_SCALE="1", LIBGL_ALWAYS_SOFTWARE="1")
        # Make an actual MP4 container with a short AAC track, using only
        # the bundled encoder. Compare the entire file across both downloads.
        with wave.open(str(home / "source.wav"), "wb") as audio:
            audio.setparams((1, 2, 44100, 0, "NONE", ""))
            audio.writeframes(bytes(88200))
        media = home / "source.mp4"
        subprocess.run([folder / "tools/ffmpeg", "-v", "error", "-i",
                        home / "source.wav", "-c:a", "aac", media], check=True)
        with ThreadingHTTPServer(("127.0.0.1", 0), Media) as server:
            server.media = media.read_bytes()
            threading.Thread(target=server.serve_forever, daemon=True).start()
            try:
                exercise(folder, server)
            finally:
                server.shutdown()
        assert not (home / ".config/ytdlp-gui").exists()
        assert not (home / "Downloads").exists()
    print("Packaged desktop download, restart, clipboard, duplicate deletion and clear passed.")


if __name__ == "__main__":
    main()
