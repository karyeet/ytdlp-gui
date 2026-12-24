package tools

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestCancelSandbox(t *testing.T) {
	if os.Getenv("SANDBOX_DELAY") == "yes" {
		time.Sleep(30 * time.Second)
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	staged, err := Stage(Paths{YTDLP: self, Deno: self}, base)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, staged.YTDLP, "-test.run=^TestCancelSandbox$")
	cmd.Dir = filepath.Join(base, "work")
	if err := os.Mkdir(cmd.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(Environment(filepath.Dir(cmd.Path), cmd.Dir), "SANDBOX_DELAY=yes")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	cmd.Stderr = io.Discard
	wait, err := Start(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := wait(); err == nil {
		t.Fatal("child survived cancellation")
	}
}
