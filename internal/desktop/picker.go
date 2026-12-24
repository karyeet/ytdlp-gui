package desktop

import (
	"net/url"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/storage"

	"github.com/karyeet/ytdlp-gui/internal/folderpicker"
	"github.com/karyeet/ytdlp-gui/internal/validate"
)

// An empty result with no error is a deliberate Cancel. Only a failure
// should open a second picker.
var pickNativeFolder = folderpicker.Choose

func (w *window) chooseFolder() {
	parent, ok := w.win.(driver.NativeWindow)
	if !ok {
		w.builtInFolder()
		return
	}
	current := w.folder
	w.folderButton.Disable()
	parent.RunNative(func(owner any) {
		go func() {
			path, err := pickNativeFolder(owner, current)
			if err == nil && path != "" {
				if !validate.LocalPath(path) {
					err = folderpicker.ErrUnavailable
				} else if info, statErr := os.Stat(path); statErr != nil || !info.IsDir() {
					err = folderpicker.ErrUnavailable
				}
			}
			fyne.Do(func() {
				if w.closing {
					return
				}
				w.folderButton.Enable()
				if err != nil {
					w.builtInFolder()
				} else if path != "" {
					w.saveFolder(path)
				}
			})
		}()
	})
}

func (w *window) builtInFolder() {
	picker := dialog.NewFolderOpen(w.selectFolder, w.win)
	if location, err := storage.ListerForURI(storage.NewFileURI(w.folder)); err == nil {
		picker.SetLocation(location)
	}
	picker.Show()
}

func (w *window) saveFolder(path string) {
	w.folder = path
	w.app.Preferences().SetString("folder", storedPath(path))
	w.updateFolderLabel()
}

func (w *window) updateFolderLabel() {
	name := filepath.Base(w.folder)
	if chars := []rune(name); len(chars) > 13 {
		name = string(chars[:12]) + "…"
	}
	w.folderButton.SetText(name)
}

func (w *window) selectFolder(dir fyne.ListableURI, err error) {
	if err != nil {
		dialog.ShowError(err, w.win)
		return
	}
	if dir == nil {
		return
	}
	path := filepath.FromSlash(dir.Path())
	if dir.Scheme() != "file" || !validate.LocalPath(path) {
		dialog.ShowInformation("Invalid folder", "Choose a local folder.", w.win)
		return
	}
	w.saveFolder(path)
}

func (w *window) openFolder(path string) {
	if !validate.LocalPath(path) {
		dialog.ShowInformation("Invalid folder", "Choose a local folder.", w.win)
		return
	}
	if err := os.MkdirAll(path, 0755); err != nil {
		dialog.ShowError(err, w.win)
		return
	}
	target, err := url.Parse(storage.NewFileURI(path).String())
	if err == nil {
		err = w.app.OpenURL(target)
	}
	if err != nil {
		dialog.ShowError(err, w.win)
	}
}
