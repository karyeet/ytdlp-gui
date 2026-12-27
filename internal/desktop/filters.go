package desktop

import (
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Keep the applied limit separate from edits until Enter or loss of focus.
type parallelEntry struct {
	widget.Entry
	limit int
}

func (e *parallelEntry) FocusLost() {
	e.Entry.FocusLost()
	e.OnSubmitted(e.Text)
}

func (e *parallelEntry) setLimit(limit int) {
	e.limit = limit
	e.SetText(strconv.Itoa(limit))
}

func newParallelEntry(changed func()) *parallelEntry {
	e := &parallelEntry{}
	e.ExtendBaseWidget(e)
	e.OnSubmitted = func(text string) {
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || n < 1 || n == e.limit {
			e.setLimit(e.limit)
			return
		}
		e.setLimit(n)
		changed()
	}
	e.setLimit(1)
	return e
}

func (w *window) filters() fyne.CanvasObject {
	w.count = caption("")
	w.filter = "All"
	tabs := container.NewHBox()
	markers := map[string]*canvas.Rectangle{}
	for _, name := range []string{"All", "Video", "Audio", "In progress", "Finished", "Failed"} {
		line := canvas.NewRectangle(color.Transparent)
		line.SetMinSize(fyne.NewSize(1, 2))
		markers[name] = line
		if name == "All" {
			line.FillColor = theme.PrimaryColor()
		}
		b := quietButton(name, nil, func() {
			markers[w.filter].FillColor = color.Transparent
			markers[w.filter].Refresh()
			line.FillColor = theme.PrimaryColor()
			line.Refresh()
			w.filter = name
			w.refresh()
		})
		if name == "All" {
			w.showAll = b.OnTapped
		}
		tabs.Add(container.NewVBox(b, line))
	}
	w.search = widget.NewEntry()
	w.search.SetPlaceHolder("Search downloads")
	w.search.OnChanged = func(string) { w.refresh() }
	w.search.Hide()
	search := quietButton("", theme.SearchIcon(), func() {
		if w.search.Visible() {
			w.search.SetText("")
			w.search.Hide()
		} else {
			w.search.Show()
			w.win.Canvas().Focus(w.search)
		}
	})
	order := quietButton("", theme.MoveDownIcon(), nil)
	order.OnTapped = func() {
		w.reverse = !w.reverse
		if w.reverse {
			order.SetIcon(theme.MoveUpIcon())
		} else {
			order.SetIcon(theme.MoveDownIcon())
		}
		w.refresh()
	}
	w.retryDefault = widget.NewCheck("Retry on error", nil)
	w.retryDefault.SetChecked(w.app.Preferences().Bool("retry"))
	w.retryDefault.OnChanged = func(checked bool) { w.app.Preferences().SetBool("retry", checked) }
	w.parallel = newParallelEntry(w.startNext)
	limitBox := container.NewGridWrap(fyne.NewSize(62, w.parallel.MinSize().Height), w.parallel)
	clear := quietButton("Clear finished", nil, func() {
		w.jobs = slices.DeleteFunc(w.jobs, func(j *item) bool {
			if j.state == completed || j.state == canceled {
				w.discard(j)
				return true
			}
			return false
		})
		w.saveQueue()
		w.refresh()
	})
	options := container.NewHBox(caption("Parallel downloads"), limitBox, w.retryDefault,
		caption("Codec Format"), w.codec, layout.NewSpacer(), clear)
	filters := container.NewHBox(tabs, layout.NewSpacer(), w.count, search, order)
	return container.NewPadded(container.NewVBox(options, w.search, filters))
}

func (j *item) matches(filter string) bool {
	switch filter {
	case "All":
		return true
	case "In progress":
		return j.state == active || j.state == waiting || j.state == paused || j.state == retrying
	case "Finished":
		return j.state == completed
	case "Failed":
		return j.state == failed
	default:
		return filter == j.Media
	}
}

func (w *window) refresh() {
	w.visible = w.visible[:0]
	query := strings.ToLower(strings.TrimSpace(w.search.Text))
	for _, j := range w.jobs {
		if j.matches(w.filter) && (query == "" ||
			strings.Contains(strings.ToLower(j.title+" "+j.meta.Uploader), query) ||
			strings.Contains(strings.ToLower(j.rowTitle()), query)) {
			w.visible = append(w.visible, j)
		}
	}
	if w.reverse {
		slices.Reverse(w.visible)
	}
	n := len(w.visible)
	label := fmt.Sprintf("%d items", n)
	if n == 1 {
		label = "1 item"
	}
	w.count.SetText(label)
	if n == 0 {
		title := "No downloads yet"
		if w.filter != "All" {
			title = "No " + strings.ToLower(w.filter) + " downloads"
		}
		if query != "" {
			title = "No matches"
		}
		w.empty.SetText(title)
		w.placeholder.Show()
		w.list.Hide()
	} else {
		w.placeholder.Hide()
		w.list.Show()
		w.list.fitRows()
		w.list.Refresh()
	}
}
