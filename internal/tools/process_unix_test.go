//go:build linux || darwin

package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStagedProcess(t *testing.T) {
	work := t.TempDir()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Stage(Paths{YTDLP: path}, work); err == nil {
		t.Fatal("missing runtime accepted")
	}
	want := Paths{YTDLP: path, Deno: path}
	got, err := Stage(want, work)
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	cmd := exec.CommandContext(t.Context(), got.YTDLP, "-test.run=^$")
	cmd.Dir = work
	cmd.Env = Environment(filepath.Dir(path), work)
	wait, err := Start(t.Context(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
}
