package desktop

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

func TestRetryChoices(t *testing.T) {
	w := desktop(t)
	w.jobs = queue{{state: active}}
	if w.retryDefault.Checked || w.retryDefault.Text != "Retry on error" {
		t.Fatal("retry must be opt-in")
	}
	test.TapAt(w.retryDefault, fyne.NewPos(10, w.retryDefault.Size().Height/2))
	w.add("https://example.org/1\nhttps://example.org/2")
	w.filters()
	if !w.retryDefault.Checked {
		t.Fatal("lost default")
	}
	test.TapAt(w.retryDefault, fyne.NewPos(10, w.retryDefault.Size().Height/2))
	w.add("https://example.org/3")
	a, b, c := w.jobs[1], w.jobs[2], w.jobs[3]
	if !a.retry || !b.retry || c.retry {
		t.Fatal("the default should affect only new downloads")
	}
	r := newRow().(*row)
	w.list.UpdateItem(1, r)
	test.Tap(r.retry)
	if a.retry || !b.retry || w.retryDefault.Checked {
		t.Fatal("override leaked to another job")
	}
	w.list.UpdateItem(2, r)
	w.list.UpdateItem(3, r)
	if r.retry.Checked || !b.retry {
		t.Fatal("recycled checkbox changed a different job")
	}
	c.state = completed
	w.list.UpdateItem(3, r)
	if r.retry.Visible() {
		t.Fatal("completed job offers retry")
	}
}

func TestBackoffSchedule(t *testing.T) {
	j := &item{retry: true, state: failed}
	now := time.Unix(1000, 0)
	for i, seconds := range []int{5, 10, 20, 40, 80} {
		j.state = failed
		j.scheduleRetry(now)
		if j.state != retrying || j.attempts != i+1 || j.retryAt != now.Add(time.Duration(seconds)*time.Second).UnixMilli() {
			t.Fatalf("delay on retry %d: %+v", i+1, j)
		}
		if !strings.Contains(j.description(), "Retry") || !j.matches("In progress") {
			t.Fatal("missing retry status")
		}
	}
	j.state = failed
	j.scheduleRetry(now)
	if j.state != failed {
		t.Fatal("retry loop did not stop")
	}
}

func TestRetryTimerAndQueue(t *testing.T) {
	stubTool(t, "save")
	w := desktop(t)
	step := eventLoop(t, w)
	d := download{Link: "https://example.org", Folder: t.TempDir(), Media: "Video", Quality: "Best", Format: "MP4"}
	first := &item{id: newID(), download: d, retry: true, state: active, cancel: func() {}}
	next := &item{id: newID(), download: d, state: waiting}
	w.jobs = queue{first, next}
	w.finished(first, downloadFailure("offline"))
	if first.state != retrying || first.timer == nil || next.state != active {
		t.Fatal("waiting for retry occupied a download slot")
	}
	// Keep the retry pending even on a slow CI worker.
	first.timer.Reset(time.Hour)
	for next.state == active {
		step()
	}
	if next.state != completed || !w.jobs.busy() {
		t.Fatal("retry not pending", next.status)
	}
	first.timer.Reset(0)
	for w.jobs.busy() {
		step()
	}
	if first.state != completed || first.timer != nil {
		t.Fatal(first.status)
	}
	checkFile(t, first.file, "bytes")
}

func TestStopRetry(t *testing.T) {
	stubTool(t, "private")
	w := desktop(t)
	step := eventLoop(t, w)
	w.folder = t.TempDir()
	w.retryDefault.SetChecked(true)
	w.add("https://example.org/video")
	j := w.jobs[0]
	for j.state == active {
		step()
	}
	if j.state != retrying || j.timer == nil {
		t.Fatal("downloader error did not schedule a retry", j.status)
	}
	due := j.retryAt
	r := newRow().(*row)
	w.list.UpdateItem(0, r)
	test.Tap(r.retry)
	w.retryReady(j, due)
	if j.state != failed || j.status != "private recording" || j.timer != nil || w.jobs.busy() {
		t.Fatal("retry survived opt-out")
	}
	j.retry = true
	j.scheduleRetry(time.Now())
	w.startNext()
	w.confirmRemove(j)
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Remove from queue"))
	if len(w.jobs) != 0 || j.timer != nil {
		t.Fatal("removed download kept retry timer")
	}
}

func TestRetryRestart(t *testing.T) {
	w := desktop(t)
	w.store = openTestQueue(t, t.TempDir())
	d := download{Link: "https://example.org", Folder: t.TempDir(), Media: "Video", Quality: "Best", Format: "MP4"}
	j := &item{id: newID(), download: d, state: active, retry: true, cancel: func() {}}
	w.jobs = queue{j}
	w.finished(j, downloadFailure("offline"))
	w.close()
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), theme.ConfirmIcon().Name()))
	if j.timer != nil {
		t.Fatal("timer survived shutdown")
	}
	next := desktop(t)
	next.store = w.store
	next.restoreQueue()
	j2 := next.jobs[0]
	if !j2.retry || j2.attempts != 1 || j2.timer != nil || j2.retryAt != j.retryAt {
		t.Fatal("incorrect retry after restore")
	}
	test.Tap(button(t, next.win.Canvas().Overlays().Top(), theme.ConfirmIcon().Name()))
	if j2.timer == nil || next.jobs.running() != 0 {
		t.Fatal("ignored remaining delay")
	}
	next.jobs = append(next.jobs, &item{state: active})
	next.refresh()
	r := newRow().(*row)
	next.list.UpdateItem(0, r)
	test.Tap(r.action)
	if j2.timer != nil || j2.state != waiting || j2.attempts != 0 {
		t.Fatal("manual retry kept backoff")
	}
}

func TestRetryExceptions(t *testing.T) {
	w := desktop(t)
	for _, err := range []error{context.Canceled, os.ErrPermission, errors.New("invalid output"), nil, downloadFailure("disabled")} {
		j := &item{state: active, cancel: func() {}, retry: err != downloadFailure("disabled")}
		w.jobs = queue{j}
		w.finished(j, err)
		if j.timer != nil || w.jobs.busy() {
			t.Fatalf("retried %v", err)
		}
	}
}
