// Package desktop owns the Fyne window, persistent queue and download scheduling.
package desktop

import (
	"context"
	"net/http"
	"net/url"
	"os"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type window struct {
	retryDefault                           *widget.Check
	store                                  *queueStore
	parallel                               *parallelEntry
	app                                    fyne.App
	win                                    fyne.Window
	media, quality, audioFormat, subtitles *widget.Select
	codec                                  *widget.Select
	subtitleLanguages                      string
	folder                                 string
	folderButton                           *widget.Button
	entry                                  *widget.Entry
	count, empty                           *widget.Label
	list                                   *downloadList
	placeholder                            *fyne.Container
	showAll                                func()
	filter                                 string
	jobs, visible                          queue
	closing                                bool
	banner                                 *fyne.Container
	search                                 *widget.Entry
	reverse                                bool
	recordLink                             func(string)
}

// Run initializes portable storage before Fyne opens its preferences.
func Run(newApplication func(string) fyne.App, buildVersion, repo, hashes string) {
	repository, packagedHashes = repo, hashes
	var err error
	portableRoot, err = setupPortable(applicationPath)
	if err != nil {
		win := newApplication("").NewWindow("yt-dlp GUI")
		win.SetContent(container.NewPadded(widget.NewLabel("Cannot open portable data. Extract the archive to a writable local folder.")))
		win.ShowAndRun()
		return
	}
	showWindow(newApplication("com.github.karyeet.ytdlp-gui"), buildVersion)
}

func showWindow(a fyne.App, version string) {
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
