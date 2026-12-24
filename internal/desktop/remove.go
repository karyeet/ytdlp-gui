package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/karyeet/ytdlp-gui/internal/validate"
)

func (j *item) canDeleteFile() bool {
	return j.state == completed && j.saved != nil && validate.OutputPath(j.Folder, j.file)
}

// Recheck the published file after confirmation. The user may have moved,
// replaced or edited it since the download finished.
func (j *item) deleteFile() error {
	if !j.canDeleteFile() {
		return errors.New("Cannot verify the downloaded file.")
	}
	dir, err := os.OpenRoot(j.Folder)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(j.file)
	current, err := dir.Lstat(name)
	if err != nil {
		return err
	}
	if !current.Mode().IsRegular() || !os.SameFile(j.saved, current) ||
		current.Size() != j.saved.Size() || !current.ModTime().Equal(j.saved.ModTime()) {
		return errors.New("The file has changed since it was downloaded. It was not deleted.")
	}
	return dir.Remove(name)
}

func (w *window) confirmRemove(j *item) {
	target := *j
	text := target.title
	name := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	name.Wrapping = fyne.TextWrapWord
	erase := widget.NewCheck("Also permanently delete this file", nil)
	if target.canDeleteFile() {
		name.SetText(filepath.Base(target.file))
		text = target.Folder
	} else {
		name.Hide()
		erase.Hide()
	}
	label := widget.NewLabel(text)
	label.Wrapping = fyne.TextWrapWord
	scroll := container.NewVScroll(label)
	scroll.SetMinSize(fyne.NewSize(400, 70))
	d := dialog.NewCustomConfirm("Remove download?", "Remove from queue", "Cancel",
		container.NewVBox(name, scroll, erase), func(ok bool) {
			idx := slices.Index(w.jobs, j)
			if !ok || idx < 0 {
				return
			}
			// A queued download may start while the dialog is open.
			if j.state == active {
				dialog.ShowInformation("Download in progress", "Cancel the download before removing it.", w.win)
				return
			}
			if erase.Checked {
				// The dialog authorizes only the path and file shown when it opened.
				if !j.canDeleteFile() || j.file != target.file || !os.SameFile(j.saved, target.saved) {
					dialog.ShowError(errors.New("The selected download changed. No file was deleted."), w.win)
					return
				}
				if err := target.deleteFile(); err != nil {
					dialog.ShowError(err, w.win)
					return
				}
			}
			w.discard(j)
			w.jobs = slices.Delete(w.jobs, idx, idx+1)
			w.saveQueue()
			w.refresh()
		}, w.win)
	erase.OnChanged = func(checked bool) {
		if checked {
			d.SetConfirmImportance(widget.DangerImportance)
			d.SetConfirmText("Delete file")
		} else {
			d.SetConfirmImportance(widget.HighImportance)
			d.SetConfirmText("Remove from queue")
		}
	}
	d.Show()
}
