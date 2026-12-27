//go:build linux || darwin

package desktop

import (
	"net/url"
	"testing"

	"fyne.io/fyne/v2"
)

type folderObserver struct {
	fyne.App
	open func(string) error
}

func (a folderObserver) OpenURL(target *url.URL) error {
	return a.open(target.Path)
}

func watchFolderOpen(t *testing.T, w *window, open func(string) error) {
	w.app = folderObserver{w.app, open}
}
