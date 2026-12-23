package main

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

var playIndicator = fyne.NewStaticResource("play.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><path d="M5 2 L18 10 L5 18 Z" stroke="#444" stroke-width="0.8" fill="#fff"/></svg>`))

type row struct {
	retry *widget.Check
	widget.BaseWidget
	icon           *widget.Icon
	cover          *canvas.Image
	title, detail  *widget.Label
	action, remove *widget.Button
}

func newRow() fyne.CanvasObject {
	r := &row{
		retry:  widget.NewCheck("Auto-retry", nil),
		icon:   widget.NewIcon(theme.MediaVideoIcon()),
		title:  widget.NewLabel(""),
		cover:  canvas.NewImageFromImage(nil),
		detail: widget.NewLabel(""),
		action: widget.NewButton("Cancel", nil),
		remove: quietButton("", theme.DeleteIcon(), nil),
	}
	r.cover.FillMode = canvas.ImageFillStretch
	r.cover.Hide()
	r.title.Truncation = fyne.TextTruncateEllipsis
	r.detail.Truncation = fyne.TextTruncateEllipsis
	r.detail.SizeName = theme.SizeNameCaptionText
	r.action.Importance = widget.LowImportance
	r.ExtendBaseWidget(r)
	return r
}

func (r *row) CreateRenderer() fyne.WidgetRenderer {
	tile := canvas.NewRectangle(theme.Color(theme.ColorNameBackground))
	tile.CornerRadius = 2
	art := container.NewGridWrap(fyne.NewSize(72, 40.5), container.NewStack(tile, r.cover, container.NewCenter(r.icon)))
	content := container.NewPadded(container.NewBorder(nil, nil, container.NewCenter(art),
		container.NewCenter(container.NewHBox(r.retry, r.action, r.remove)), container.New(layout.NewCustomPaddedVBoxLayout(-8), r.title, r.detail)))
	return widget.NewSimpleRenderer(content)
}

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
		if j.media == "Audio" {
			icon = theme.MediaMusicIcon()
		}
		r.icon.SetResource(icon)
		r.cover.Image = j.cover
		if j.cover != nil {
			if j.media == "Video" {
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
			r.action.OnTapped = func() { w.openFolder(j.folder) }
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
			path = j.folder
		}
		detail := widget.NewLabel(j.title + "\n\n" + j.status + "\n\n" + path + "\n" + j.link)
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

func (w *window) add(raw string) {
	links := strings.Split(strings.TrimSpace(raw), "\n")
	for i, link := range links {
		links[i] = strings.TrimSpace(link)
		if !validLink(links[i]) {
			dialog.ShowInformation("Invalid link", "Enter one HTTP or HTTPS link per line.", w.win)
			return
		}
	}
	if w.closing {
		return
	}
	for _, link := range links {
		d := download{link: link, folder: w.folder, media: w.media.Selected, quality: w.quality.Selected, format: w.format.Selected, subtitles: w.subtitleLanguages}
		w.jobs = append(w.jobs, &item{retry: w.retryDefault.Checked, id: newID(), download: d, state: waiting, title: link, status: "Queued"})
		w.recordLink(link)
	}
	if w.entry.Text == raw {
		w.entry.SetText("")
	}
	w.search.SetText("")
	if !w.jobs[len(w.jobs)-1].matches(w.filter) {
		w.showAll()
	}
	w.startNext()
	if w.reverse {
		w.list.ScrollToTop()
	} else {
		w.list.ScrollToBottom()
	}
}

// The UI owns all queue state. Only the subprocess and stream reader run off-thread.
func (w *window) startNext() {
	for _, j := range w.jobs {
		if !w.closing && j.state == retrying && j.timer == nil {
			w.armRetry(j)
		}
	}
	for !w.closing {
		j := w.jobs.next(w.parallel.limit)
		if j == nil {
			break
		}
		w.start(j)
	}
	w.saveQueue()
	w.refresh()
}

func (w *window) start(j *item) {
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	j.state, j.status = active, "Starting…"
	work := ""
	if w.store != nil {
		work = w.store.work(j.id)
	}
	go func() {
		err := j.download.runWithWork(ctx, work, func(p progress) {
			fyne.Do(func() {
				j.update(p)
				if w.search.Text != "" {
					w.refresh()
				} else {
					w.list.Refresh()
				}
			})
		})
		fyne.Do(func() { w.finished(j, err) })
	}()
}

func (w *window) finished(j *item, err error) {
	j.finish(err)
	if w.closing {
		if j.state == paused {
			j.state, j.status = waiting, "Queued"
		}
		w.saveQueue()
		if w.jobs.running() == 0 {
			w.win.Close()
		}
		return
	}
	if _, ok := err.(downloadFailure); ok {
		j.scheduleRetry(time.Now())
	}
	w.startNext()
}
