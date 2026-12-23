package main

import (
	"context"
	"fmt"
	"image/color"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type greenTheme struct{ fyne.Theme }

func (t greenTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNamePrimary || name == theme.ColorNameSuccess {
		if variant == theme.VariantDark {
			return color.NRGBA{100, 217, 153, 255}
		}
		return color.NRGBA{37, 128, 5, 255}
	}
	if variant == theme.VariantDark {
		switch name {
		case theme.ColorNameDisabled:
			// Fyne also uses this color for low-importance labels and progress.
			return color.NRGBA{177, 182, 190, 255}
		case theme.ColorNameForegroundOnPrimary:
			return color.NRGBA{15, 45, 30, 255}
		}
	} else {
		switch name {
		case theme.ColorNameBackground:
			return color.NRGBA{246, 246, 247, 255}
		case theme.ColorNameInputBackground, theme.ColorNameButton:
			return color.White
		case theme.ColorNameForeground:
			return color.NRGBA{45, 48, 53, 255}
		case theme.ColorNamePlaceHolder, theme.ColorNameDisabled:
			return color.NRGBA{103, 106, 112, 255}
		case theme.ColorNameSeparator, theme.ColorNameInputBorder:
			return color.NRGBA{224, 226, 229, 255}
		}
	}
	return t.Theme.Color(name, variant)
}

func (t greenTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNameInnerPadding:
		return 6
	case theme.SizeNameInlineIcon:
		return 17
	case theme.SizeNameText:
		return 13
	case theme.SizeNameCaptionText:
		return 12
	case theme.SizeNameInputRadius, theme.SizeNameButtonRadius:
		return 2
	}
	return t.Theme.Size(name)
}

type window struct {
	retryDefault                      *widget.Check
	store                             *queueStore
	parallel                          *parallelEntry
	app                               fyne.App
	win                               fyne.Window
	media, quality, format, subtitles *widget.Select
	subtitleLanguages                 string
	folder                            string
	folderButton                      *widget.Button
	entry                             *widget.Entry
	count, empty                      *widget.Label
	list                              *downloadList
	placeholder                       *fyne.Container
	showAll                           func()
	filter                            string
	jobs, visible                     queue
	closing                           bool
	banner                            *fyne.Container
	search                            *widget.Entry
	reverse                           bool
	recordLink                        func(string)
}

var newApplication = app.NewWithID

func main() {
	var err error
	portableRoot, err = setupPortable(applicationPath)
	if err != nil {
		win := newApplication("").NewWindow("yt-dlp GUI")
		win.SetContent(container.NewPadded(widget.NewLabel("Cannot open portable data. Extract the archive to a writable local folder.")))
		win.ShowAndRun()
		return
	}
	run(newApplication("com.github.karyeet.ytdlp-gui"))
}

func run(a fyne.App) {
	a.Settings().SetTheme(greenTheme{theme.DefaultTheme()})
	a.SetIcon(appIcon)
	w := &window{app: a, win: a.NewWindow("yt-dlp GUI")}
	w.win.SetContent(w.content())
	w.win.Resize(fyne.NewSize(900, 540))
	w.win.SetCloseIntercept(w.close)
	w.win.Canvas().Focus(w.entry)
	config, _ := os.UserConfigDir()
	cache, _ := os.UserCacheDir()
	store, err := openQueue(config, cache)
	if err != nil {
		dialog.ShowError(err, w.win)
	} else {
		defer store.lock.Close()
		w.store = store
		w.restoreQueue()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go w.notifyUpdate(ctx, http.DefaultClient, version)
	w.win.ShowAndRun()
}

func (w *window) notifyUpdate(ctx context.Context, client *http.Client, current string) {
	if tag := checkUpdate(ctx, client, current); tag != "" {
		fyne.Do(func() { w.showUpdate(tag) })
	}
}

func surface(content fyne.CanvasObject) fyne.CanvasObject {
	return container.NewStack(canvas.NewRectangle(theme.Color(theme.ColorNameInputBackground)), content)
}

func (w *window) content() fyne.CanvasObject {
	w.banner = container.NewVBox()
	w.banner.Hide()
	top := container.NewVBox(w.banner, surface(w.toolbar()), widget.NewSeparator(), w.filters())
	return container.NewBorder(top, surface(w.footer()), nil, nil, container.NewPadded(w.library()))
}

func (w *window) showUpdate(tag string) {
	target, _ := url.Parse(releaseURL(tag))
	link := widget.NewHyperlink("Update available · "+tag+"  —  View on GitHub", target)
	dismiss := quietButton("", theme.CancelIcon(), w.banner.Hide)
	w.banner.Add(container.NewBorder(nil, nil, nil, dismiss, link))
	w.banner.Show()
}

func quietButton(text string, icon fyne.Resource, tapped func()) *widget.Button {
	b := widget.NewButtonWithIcon(text, icon, tapped)
	b.Importance = widget.LowImportance
	return b
}

func (w *window) close() {
	if !w.jobs.busy() {
		w.closing = true
		w.win.Close()
		return
	}
	if w.closing {
		return
	}
	dialog.ShowConfirm("Pause downloads?", "Close and keep your queue? Downloads can resume where the source supports it.", func(ok bool) {
		if !ok {
			return
		}
		w.closing = true
		for _, j := range w.jobs {
			j.stopRetry()
			if j.state == active {
				j.cancel()
			}
		}
		if w.jobs.running() == 0 {
			w.win.Close()
		}
	}, w.win)
}

func (w *window) toolbar() fyne.CanvasObject {
	paste := widget.NewButtonWithIcon("Paste Link", theme.ContentPasteIcon(), func() {
		w.add(w.win.Clipboard().Content())
	})
	paste.Importance = widget.HighImportance
	w.quality = widget.NewSelect(qualities, nil)
	w.quality.SetSelectedIndex(0)
	w.format = widget.NewSelect(videoFormats, nil)
	w.subtitles = widget.NewSelect([]string{"None", "Languages"}, nil)
	w.subtitles.PlaceHolder = "Languages"
	w.subtitles.OnChanged = w.selectSubtitles
	w.subtitles.SetSelected("None")
	w.media = widget.NewSelect(mediaTypes, func(media string) {
		if media == "Audio" {
			w.quality.Disable()
			w.subtitles.Disable()
			w.format.Options = audioFormats
		} else {
			w.quality.Enable()
			w.subtitles.Enable()
			w.format.Options = videoFormats
		}
		w.format.SetSelectedIndex(0)
		w.format.Refresh()
	})
	w.media.PlaceHolder = "Video"
	w.quality.PlaceHolder = "2160p"
	w.format.PlaceHolder = "Original"
	w.media.SetSelectedIndex(0)
	w.folder = restorePath(w.app.Preferences().String("folder"))
	if !localPath(w.folder) {
		home, _ := os.UserHomeDir()
		if portableRoot != "" {
			home = portableRoot
		}
		w.folder = filepath.Join(home, "Downloads")
	}
	folder := quietButton("", theme.MenuDropDownIcon(), nil)
	w.folderButton = folder
	folder.IconPlacement = widget.ButtonIconTrailingText
	w.updateFolderLabel()
	folder.OnTapped = w.chooseFolder
	open := quietButton("", theme.FolderOpenIcon(), func() { w.openFolder(w.folder) })
	controls := container.New(layout.NewCustomPaddedHBoxLayout(2), paste, layout.NewSpacer(), w.media, caption("Quality"), w.quality, w.format, caption("Subtitles"), w.subtitles, caption("Save to"), folder, layout.NewSpacer(), open)
	return container.NewPadded(container.NewPadded(controls))
}

func caption(text string) *widget.Label {
	label := widget.NewLabel(text)
	label.Importance = widget.LowImportance
	return label
}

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
	if dir.Scheme() != "file" || !localPath(path) {
		dialog.ShowInformation("Invalid folder", "Choose a local folder.", w.win)
		return
	}
	w.saveFolder(path)
}

func (w *window) openFolder(path string) {
	if !localPath(path) {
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
	options := container.NewHBox(caption("Parallel downloads"), limitBox, w.retryDefault, layout.NewSpacer(), w.count, search, order, clear)
	return container.NewPadded(container.NewVBox(options, w.search, tabs))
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
		return filter == j.media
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
