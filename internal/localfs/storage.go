// Package localfs manages private application files and resumable download data.
package localfs

import (
	"errors"
	"os"
	"path/filepath"
)

func ReplaceFile(path string, data []byte, mode os.FileMode) bool {
	dir, err := os.MkdirTemp(filepath.Dir(path), ".stage-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "file")
	return os.WriteFile(tmp, data, mode) == nil && os.Rename(tmp, path) == nil
}

// Never place resumable downloads in a linked application directory.
func QueueDir(path string) (string, error) {
	createErr := os.MkdirAll(path, 0700)
	info, err := os.Lstat(path)
	if createErr != nil || err != nil || !info.IsDir() {
		return "", errors.New("Unsafe queue directory.")
	}
	return filepath.EvalSymlinks(path)
}
