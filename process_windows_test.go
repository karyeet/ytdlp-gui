package main

import (
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestWindowsAppContainer(t *testing.T) {
	// A successful exit from a normal user process does not meet this contract.
	if os.Getenv("IN_CHILD") == "yes" {
		if len(os.Args) != 5 || os.Args[3] != `C:\Local media & interviews\March` || os.Args[4] != "https://example.org/?a=A+B&b=4%25#part" {
			os.Exit(4)
		}
		var active uint32
		var size uint32
		if windows.GetTokenInformation(windows.GetCurrentProcessToken(), 29, (*byte)(unsafe.Pointer(&active)), 4, &size) != nil || active != 1 {
			os.Exit(2)
		}
		os.Exit(0)
	}
	path := stubTool(t, "")
	base := t.TempDir()
	work := filepath.Join(base, "work")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	staged, err := stageTools(toolset{ytdlp: path}, base)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), staged.ytdlp, "-test.run=^TestWindowsAppContainer$", "--", `C:\Local media & interviews\March`, "https://example.org/?a=A+B&b=4%25#part")
	cmd.Dir = work
	cmd.Env = append(cleanEnvironment(filepath.Dir(cmd.Path), work), "IN_CHILD=yes")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pipe.Close()
	cmd.Stderr = &diagnostics{}
	wait, err := startTool(t.Context(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
}
