package desktop

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func (w *window) footer() fyne.CanvasObject {
	w.entry = widget.NewEntry()
	w.entry.SetPlaceHolder("Paste a video or audio URL")
	w.entry.OnSubmitted = w.add
	w.entry.ActionItem = quietButton("", theme.CancelIcon(), func() { w.entry.SetText(""); w.win.Canvas().Focus(w.entry) })
	w.entry.SetIcon(theme.SearchIcon())
	goButton := widget.NewButton("Go", func() { w.add(w.entry.Text) })
	home := quietButton("", theme.HomeIcon(), func() { w.showAll(); w.search.SetText(""); w.list.ScrollToTop() })
	back := quietButton("", theme.NavigateBackIcon(), nil)
	next := quietButton("", theme.NavigateNextIcon(), nil)
	var history []string
	var draft string
	index := 0
	navigate := func(i int) {
		index = i
		if i == len(history) {
			w.entry.SetText(draft)
			next.Disable()
		} else {
			w.entry.SetText(history[i])
			next.Enable()
		}
		if i == 0 {
			back.Disable()
		} else {
			back.Enable()
		}
	}
	navigate(0)
	back.OnTapped = func() {
		if index == len(history) {
			draft = w.entry.Text
		}
		navigate(index - 1)
	}
	next.OnTapped = func() { navigate(index + 1) }
	w.recordLink = func(link string) {
		history = append(history, link)
		index = len(history)
		back.Enable()
		next.Disable()
	}
	return container.NewPadded(container.NewPadded(container.NewBorder(nil, nil, container.NewHBox(home, back, next), container.NewGridWrap(fyne.NewSize(68, 34), goButton), w.entry)))
}
