package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsSystemTool(t *testing.T) {
	t.Setenv("SystemRoot", t.TempDir())
	path, err := taskkillPath()
	if err != nil || !filepath.IsAbs(path) || filepath.Base(path) != "taskkill.exe" || strings.HasPrefix(path, os.Getenv("SystemRoot")) {
		t.Fatalf("unexpected system tool: %q %v", path, err)
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		t.Fatal("missing taskkill.exe")
	}
}

func TestWindowsArgumentRoundTrip(t *testing.T) {
	const link = "https://example.org/watch?x=one&y=A+B;count=4%25#part"
	const dir = `C:\Local media & interviews\March`
	if os.Getenv("YTDLP_GUI_TEST_CHILD") == "1" {
		if len(os.Args) != 6 || os.Args[4] != dir || os.Args[5] != link {
			t.Fatalf("arguments changed: %q", os.Args)
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestWindowsArgumentRoundTrip$", "--", "destination", dir, link)
	configureProcess(cmd)
	cmd.Env = append(os.Environ(), "YTDLP_GUI_TEST_CHILD=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("argument check failed: %v %s", err, out)
	}
}
