"""Run from the repository root, without third-party test dependencies."""
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest
import zipfile


class CIProtection(unittest.TestCase):
    def test_immutable_references(self):
        for path in Path(".github/workflows").glob("*.y*ml"):
            for ref in re.findall(r"\buses:\s*(\S+)", path.read_text()):
                self.assertTrue(re.fullmatch(r"[\w.-]+/[\w.-]+@[0-9a-f]{40}", ref))
        stages = {"scratch"}
        for line in Path("Dockerfile").read_text().splitlines():
            if line.startswith("FROM "):
                _, base, _, name = line.split()
                if base not in stages:
                    self.assertTrue(re.search(r"@sha256:[0-9a-f]{64}$", base))
                stages.add(name)

    def test_no_persistent_checkout_or_build_secrets(self):
        workflow = Path(".github/workflows/build.yml").read_text()
        self.assertEqual(workflow.count("uses: actions/checkout@"),
                         workflow.count("persist-credentials: false"))
        self.assertFalse("secrets." in workflow)
        self.assertFalse("dist/*" in workflow)
        self.assertEqual(workflow.count("github.token"), 1)
        self.assertFalse("github.token" in workflow.split("  release:")[0])

    def test_upload_guard(self):
        with tempfile.TemporaryDirectory() as root:
            folder = Path(root)
            def check(ok):
                result = subprocess.run([sys.executable, "scripts/audit.py", root],
                                        capture_output=True)
                self.assertEqual(result.returncode == 0, ok, result.stderr[:120])
                self.assertNotIn(marker, result.stderr + result.stdout)

            marker = b"ghp_" + b"X" * 36
            archive = folder / "ytdlp-gui-windows-amd64.zip"
            with zipfile.ZipFile(archive, "w") as z:
                z.writestr("tools/yt-dlp.exe", b"sample")
            check(True)
            header = b"-----BEGIN PRIVATE KEY-----"
            with zipfile.ZipFile(archive, "w") as z:
                z.writestr("tools/deno.exe", header + b"\0")
            check(True)  # Parser strings in Deno have no key material.
            for name, content in [("gh_pat", b"fixture"), ("../.env", b"test"),
                                  ("NOTICE.txt", header + b"\n" + b"A" * 64),
                                  ("tools/yt-dlp.exe", b"x" * (1024*1024-5) + marker)]:
                with zipfile.ZipFile(archive, "w") as z:
                    z.writestr(name, content)
                check(False)
            archive.unlink()
            (folder / "build.log").write_text("unexpected")
            check(False)


if __name__ == "__main__":
    unittest.main()
