package main

import (
	"errors"
	"os"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/storage"
)

// An empty result with no error is a deliberate Cancel. Only a failure
// should open a second picker.
var pickNativeFolder = nativeFolder
var pickerUnavailable = errors.New("native folder picker unavailable")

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
				if !localPath(path) {
					err = pickerUnavailable
				} else if info, statErr := os.Stat(path); statErr != nil || !info.IsDir() {
					err = pickerUnavailable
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
