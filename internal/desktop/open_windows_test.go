package desktop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

var originalProfile = map[string]string{
	"USERPROFILE":  os.Getenv("USERPROFILE"),
	"APPDATA":      os.Getenv("APPDATA"),
	"LOCALAPPDATA": os.Getenv("LOCALAPPDATA"),
	"TEMP":         os.Getenv("TEMP"),
	"TMP":          os.Getenv("TMP"),
}

func watchFolderOpen(t *testing.T, _ *window, open func(string) error) {
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		t.Fatal(err)
	}
	old := startExplorer
	t.Cleanup(func() { startExplorer = old })
	startExplorer = func(cmd *exec.Cmd) error {
		if cmd.Path != filepath.Join(dir, "explorer.exe") || cmd.Dir != dir || len(cmd.Args) != 2 {
			t.Fatal("unexpected Explorer command", cmd.Path, cmd.Args)
		}
		for key, value := range originalProfile {
			if value != "" && !slices.ContainsFunc(cmd.Env, func(pair string) bool { return strings.EqualFold(pair, key+"="+value) }) {
				t.Errorf("Explorer lost the original %s", key)
			}
		}
		return open(cmd.Args[1])
	}
}

func TestExplorerErrors(t *testing.T) {
	old := systemWindowsDirectory
	t.Cleanup(func() { systemWindowsDirectory = old })
	systemWindowsDirectory = func() (string, error) { return "", os.ErrPermission }
	if err := openDirectory(nil, t.TempDir()); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	if err := startExplorer(exec.Command(filepath.Join(t.TempDir(), "missing.exe"))); err == nil {
		t.Fatal("ignored missing Explorer")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := startExplorer(exec.Command(self, "-test.run=^$")); err != nil {
		t.Fatal(err)
	}
}
