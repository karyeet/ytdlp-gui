//go:build integration

package desktop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

// Exercise the real Explorer on a disposable Windows runner. Only close a
// window displaying this test's unique temporary folder.
func TestDesktopExplorer(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Skip("only open Explorer on a hosted Windows runner")
	}
	env := os.Environ()
	root := portableFolderTest(t)
	folder := filepath.Join(root, "Movies & music #1 50%")
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	check := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `
$ErrorActionPreference = "Stop"
$shell = New-Object -ComObject Shell.Application
for ($i=0; $i -lt 80; $i++) {
    foreach ($window in $shell.Windows()) {
        if ($window.Document.Folder.Self.Path -eq $env:EXPECTED_FOLDER) {
            $window.Quit()
            exit 0
        }
    }
    Start-Sleep -Milliseconds 250
}
exit 1
`)
	check.Env = append(env, "EXPECTED_FOLDER="+folder)
	w := desktop(t)
	w.saveFolder(folder)
	test.Tap(button(t, w.win.Content(), theme.FolderOpenIcon().Name()))
	if err := check.Run(); err != nil {
		t.Fatal("Explorer did not show the selected portable folder", err)
	}
}
