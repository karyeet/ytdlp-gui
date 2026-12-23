package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMacRuntime(t *testing.T) {
	// Probe the packaged test executable to catch missing loader permissions.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^$")
	cmd.Dir = t.TempDir()
	cmd.Env = cleanEnvironment(filepath.Dir(exe), cmd.Dir)
	var diag bytes.Buffer
	cmd.Stderr = &diag
	wait, err := startTool(t.Context(), cmd)
	if err == nil {
		err = wait()
	}
	if err != nil {
		t.Fatalf("sandbox startup: %v %.500s", err, diag.String())
	}
}
