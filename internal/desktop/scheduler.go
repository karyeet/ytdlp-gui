package desktop

import (
	"context"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	"github.com/karyeet/ytdlp-gui/internal/validate"
	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func (w *window) add(raw string) {
	links := strings.Split(strings.TrimSpace(raw), "\n")
	for i, link := range links {
		links[i] = strings.TrimSpace(link)
		if !validate.Link(links[i]) {
			dialog.ShowInformation("Invalid link", "Enter one HTTP or HTTPS link per line.", w.win)
			return
		}
	}
	if w.closing {
		return
	}
	format := "Auto"
	if w.media.Selected == "Audio" {
		format = w.audioFormat.Selected
	}
	for _, link := range links {
		d := download{
			Link: link, Folder: w.folder, Media: w.media.Selected, Quality: w.quality.Selected,
			Format: format, Subtitles: w.subtitleLanguages, Codec: w.codec.Selected,
		}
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
		err := j.download.runWithWork(ctx, work, func(p ytdlp.Progress) {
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
