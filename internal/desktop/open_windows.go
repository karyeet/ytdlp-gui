package desktop

import (
	"os"
	"os/exec"
	"path/filepath"

	"fyne.io/fyne/v2"
	"golang.org/x/sys/windows"
)

// Capture the user's environment before setupPortable redirects USERPROFILE
// and AppData for Fyne. Explorer needs the real profile to find the desktop.
var explorerEnvironment = os.Environ()
var systemWindowsDirectory = windows.GetSystemWindowsDirectory

func openDirectory(_ fyne.App, path string) error {
	dir, err := systemWindowsDirectory()
	if err != nil {
		return err
	}
	// Use the system executable and pass a single native path, without a shell
	// or file URL parsing. Never change the GUI's environment during a download.
	cmd := exec.Command(filepath.Join(dir, "explorer.exe"), path)
	cmd.Dir = dir
	cmd.Env = explorerEnvironment
	return startExplorer(cmd)
}

var startExplorer = func(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
