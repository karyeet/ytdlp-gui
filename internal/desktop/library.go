package desktop

import (
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Fyne's list stores heights by index, so refit wrapped rows when their width
// or position changes. SetItemHeight must run outside the UpdateItem callback.
type downloadList struct {
	widget.List
	window   *window
	expanded map[int]float32
}

func (l *downloadList) Resize(size fyne.Size) {
	changed := size.Width != l.Size().Width
	l.List.Resize(size)
	if changed {
		l.fitRows()
	}
}

// Show the actual name, including any collision suffix, even after a restart.
// Keep the original media title for search and download details.
func (j *item) rowTitle() string {
	if j.state == completed && j.file != "" {
		return filepath.Base(j.file)
	}
	return j.title
}

func (r *row) setText(j *item) {
	r.title.Wrapping, r.title.Truncation = fyne.TextWrapOff, fyne.TextTruncateEllipsis
	r.detail.Wrapping, r.detail.Truncation = fyne.TextWrapOff, fyne.TextTruncateEllipsis
	r.detail.Importance = widget.LowImportance
	switch j.state {
	case completed:
		r.title.Wrapping, r.title.Truncation = fyne.TextWrapWord, fyne.TextTruncateOff
	case failed:
		r.detail.Importance = widget.DangerImportance
		r.detail.Wrapping, r.detail.Truncation = fyne.TextWrapWord, fyne.TextTruncateOff
	}
	r.title.SetText(j.rowTitle())
	r.detail.SetText(j.description())
}

func (l *downloadList) fitRows() {
	// The available text width differs between Retry and Open folder.
	samples := make(map[state]*row)
	var compact float32
	for id, j := range l.window.visible {
		wrap := j.state == failed || j.state == completed
		if !wrap && l.expanded[id] == 0 {
			continue
		}
		if compact == 0 {
			compact = newRow().MinSize().Height
		}
		height := compact
		if wrap {
			sample := samples[j.state]
			if sample == nil {
				sample = newRow().(*row)
				if j.state == completed {
					sample.retry.Hide()
					sample.action.SetText("")
					sample.action.SetIcon(theme.FolderOpenIcon())
				} else {
					sample.action.SetText("Retry")
				}
				sample.Resize(fyne.NewSize(l.Size().Width, compact))
				samples[j.state] = sample
			}
			sample.setText(j)
			height = sample.MinSize().Height
		}
		if height > compact && height != l.expanded[id] {
			l.SetItemHeight(id, height)
			l.expanded[id] = height
		} else if height <= compact && l.expanded[id] != 0 {
			l.SetItemHeight(id, compact)
			delete(l.expanded, id)
		}
	}
}

func (w *window) library() fyne.CanvasObject {
	w.empty = widget.NewLabelWithStyle("", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	hint := widget.NewLabel("Paste a link above or enter a URL below.")
	image := canvas.NewImageFromResource(appIcon)
	image.FillMode = canvas.ImageFillContain
	image.SetMinSize(fyne.NewSize(48, 48))
	placeholder := container.NewCenter(container.NewVBox(image, w.empty, hint))
	w.list = &downloadList{window: w, expanded: make(map[int]float32)}
	w.list.ExtendBaseWidget(w.list)
	w.list.Length = func() int { return len(w.visible) }
	w.list.CreateItem = newRow
	w.list.UpdateItem = func(id widget.ListItemID, obj fyne.CanvasObject) {
		j := w.visible[id]
		r := obj.(*row)
		icon := theme.MediaVideoIcon()
		if j.Media == "Audio" {
			icon = theme.MediaMusicIcon()
		}
		r.icon.SetResource(icon)
		r.cover.Image = j.cover
		if j.cover != nil {
			if j.Media == "Video" {
				r.icon.SetResource(playIndicator)
				r.icon.Show()
			} else {
				r.icon.Hide()
			}
			r.cover.Show()
			r.cover.Refresh()
		} else {
			r.cover.Hide()
			r.icon.Show()
		}
		wasWrapped := r.title.Wrapping != fyne.TextWrapOff || r.detail.Wrapping != fyne.TextWrapOff
		r.setText(j)
		r.title.Refresh()
		r.detail.Refresh()
		// A list row can be rebound to a different item on every refresh.
		r.retry.OnChanged = nil
		r.retry.SetChecked(j.retry)
		if j.state == completed {
			r.retry.Hide()
		} else {
			r.retry.Show()
		}
		r.retry.OnChanged = func(checked bool) {
			j.retry = checked
			if !checked && j.state == retrying {
				j.stopRetry()
				j.state, j.retryAt = failed, 0
				w.refresh()
			}
			w.saveQueue()
		}
		r.remove.OnTapped = func() { w.confirmRemove(j) }
		if j.state == active {
			r.remove.Disable()
		} else {
			r.remove.Enable()
		}
		r.action.SetIcon(nil)
		switch j.state {
		case waiting, active:
			r.action.SetText("Cancel")
			if j.state == active {
				r.action.SetText("Pause")
			}
			r.action.OnTapped = func() {
				if j.state == active {
					j.cancel()
					j.status = "Pausing…"
				} else if j.state == waiting {
					j.state, j.status = canceled, "Canceled"
					w.discard(j)
					w.saveQueue()
				}
				w.refresh()
			}
		case failed, canceled, paused, retrying:
			r.action.SetText("Retry")
			if j.state == paused {
				r.action.SetText("Resume")
			}
			r.action.OnTapped = func() {
				j.stopRetry()
				j.attempts, j.retryAt = 0, 0
				j.file, j.bytes, j.saved = "", 0, nil
				j.state, j.status = waiting, "Queued"
				w.startNext()
			}
		case completed:
			r.action.SetText("")
			r.action.SetIcon(theme.FolderOpenIcon())
			r.action.OnTapped = func() { w.openFolder(j.Folder) }
		}
		if j.state == failed || j.state == completed || wasWrapped {
			r.Refresh()
		}
	}
	w.list.OnSelected = func(id widget.ListItemID) {
		j := w.visible[id]
		w.list.UnselectAll()
		path := j.file
		if path == "" {
			path = j.Folder
		}
		detail := widget.NewLabel(j.title + "\n\n" + j.status + "\n\n" + path + "\n" + j.Link)
		detail.Wrapping = fyne.TextWrapBreak
		detail.Selectable = true
		scroll := container.NewVScroll(detail)
		scroll.SetMinSize(fyne.NewSize(480, 200))
		dialog.ShowCustom("Download details", "Close", scroll, w.win)
	}
	w.placeholder = placeholder
	w.refresh()
	return container.NewStack(surface(w.list), placeholder)
}
