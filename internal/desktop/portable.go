package desktop

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/karyeet/ytdlp-gui/internal/localfs"
	"github.com/karyeet/ytdlp-gui/internal/validate"
)

// Set once before Fyne opens its preference store and cache.
var portableRoot string

func setupPortable(exe string) (string, error) {
	root := filepath.Dir(exe)
	if _, err := os.Lstat(filepath.Join(root, "portable.flag")); os.IsNotExist(err) {
		return "", nil
	}
	data, err := localfs.QueueDir(filepath.Join(root, "data"))
	if err != nil {
		return "", err
	}
	// Limit redirection to this process. Fyne derives its Windows preferences
	// path from USERPROFILE and its macOS paths from HOME.
	dirs := map[string][]string{
		"windows": {"USERPROFILE", "APPDATA", "LOCALAPPDATA", "TMP", "TEMP"},
		"linux":   {"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "TMPDIR"},
		"darwin":  {"HOME", "TMPDIR"},
	}
	for _, key := range dirs[runtime.GOOS] {
		_ = os.Setenv(key, data)
	}
	return root, nil
}

// Keep a portable copy movable, but respect explicitly chosen external folders.
func storedPath(path string) string {
	if portableRoot != "" && validate.Inside(portableRoot, path) {
		rel, _ := filepath.Rel(portableRoot, path)
		return rel
	}
	return path
}

func restorePath(path string) string {
	if portableRoot != "" && filepath.IsLocal(path) {
		return filepath.Join(portableRoot, path)
	}
	return path
}
