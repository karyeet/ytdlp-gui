//go:build integration

package tools

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/karyeet/ytdlp-gui/internal/validate"
)

func TestStarterSignature(t *testing.T) {
	root := os.Getenv("BUNDLE")
	sums, err := os.ReadFile(filepath.Join(root, "SHA2-256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := os.ReadFile(filepath.Join(root, "SHA2-256SUMS.sig"))
	if err != nil {
		t.Fatal(err)
	}
	hash, stamp := (signedList{sums, signature}).verify(releaseKey(), assetName())
	if stamp != starterTime || !matches(filepath.Join(root, "tools", "yt-dlp"+DownloaderSuffix), hash) {
		t.Fatal("starter mismatch", stamp, hash)
	}
}

// Run each bundled executable through the same launcher as a download.
// Only fixed version queries are logged, never user URLs or traffic.
func TestSandboxStartup(t *testing.T) {
	dir := filepath.Join(os.Getenv("BUNDLE"), "tools")
	tools, err := VerifyBundle(dir, t.TempDir(), os.Getenv("BUNDLE_HASHES"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"yt-dlp", "deno", "ffmpeg", "ffprobe"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			work := filepath.Join(base, "work")
			if err := os.Mkdir(work, 0700); err != nil {
				t.Fatal(err)
			}
			staged, err := Stage(tools, base)
			if err != nil {
				t.Fatal(err)
			}
			bin := filepath.Dir(staged.Deno)
			flag := "--version"
			if name == "ffmpeg" || name == "ffprobe" {
				flag = "-version"
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(bin, name+ExecutableSuffix), flag)
			cmd.Dir = work
			cmd.Env = Environment(bin, work)
			var diag Diagnostics
			cmd.Stderr = &diag
			pipe, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer pipe.Close()
			wait, err := Start(ctx, cmd)
			if err != nil {
				t.Fatal(err)
			}
			n, _ := io.Copy(io.Discard, pipe)
			if err := wait(); err != nil || n == 0 {
				t.Fatalf("sandbox startup: %v: %s", err, validate.DisplayText(string(diag.tail)))
			}
		})
	}
}
