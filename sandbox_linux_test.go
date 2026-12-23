package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLandlockErrors(t *testing.T) {
	if err := allowPath(-1, "/dev/null", readFile); err == nil {
		t.Fatal("bad ruleset accepted")
	}
	work := t.TempDir()
	cmd := exec.Command(filepath.Join(work, "missing"))
	cmd.Dir = work
	cmd.Env = cleanEnvironment(work, work)
	if err := restrictFiles(cmd); err == nil {
		t.Fatal("missing executable allowed")
	}
	cmd.Dir = cmd.Path
	if err := restrictFiles(cmd); err == nil {
		t.Fatal("missing work directory allowed")
	}
	if err := addRules(-1, []string{"/dev/null"}, readFile); err == nil {
		t.Fatal("rule failure ignored")
	}
	if err := addRules(-1, []string{cmd.Dir}, readFile); err != nil {
		t.Fatal(err)
	}
	if err := createAndRestrict(^uint64(0), cmd); err == nil {
		t.Fatal("unsupported rights ignored")
	}
	cmd.Dir = work
	cmd.Path, _ = os.Executable()
	cmd.Env = nil
	if err := restrictFiles(cmd); err == nil {
		t.Fatal("missing bin directory")
	}
	cmd.Env = append([]string{"USER=unused"}, cleanEnvironment("/dev/null", work)...)
	if err := restrictFiles(cmd); err == nil {
		t.Fatal("invalid tools directory accepted")
	}
	if err := addRules(-1, []string{work}, scratch); !errors.Is(err, unix.EBADF) {
		t.Fatal("restriction error ignored", err)
	}
	if err := enableRestrictions(-1, func() error { return unix.EPERM }); !errors.Is(err, unix.EPERM) {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	if err := enableRestrictions(-1, noNewPrivileges); err == nil {
		t.Fatal("invalid ruleset applied")
	}
}

func TestBlockedExecutables(t *testing.T) {
	stubTool(t, "command")
	d := download{"https://example.org", t.TempDir(), "Video", "Best", "MP4", ""}
	if err := d.run(t.Context(), func(progress) {}); err != nil {
		t.Fatal(err)
	}
}
