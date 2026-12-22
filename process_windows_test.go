package main

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsSystemTool(t *testing.T) {
	t.Setenv("SystemRoot", t.TempDir())
	path, err := taskkillPath(windows.GetSystemDirectory)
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

func TestWindowsCancellationFallback(t *testing.T) {
	for _, mode := range []string{"lookup failure", "missing tool"} {
		t.Run(mode, func(t *testing.T) {
			stubTool(t, "sleep")
			cmd := exec.CommandContext(t.Context(), findTool("yt-dlp"))
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer cmd.Process.Kill()
			missing := t.TempDir()
			err := cancelProcess(cmd.Process, func() (string, error) {
				if mode == "lookup failure" {
					return "", errors.New("no system directory")
				}
				return missing, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil || cmd.ProcessState == nil || cmd.ProcessState.Success() {
				t.Fatal("helper was not stopped")
			}
		})
	}
}
