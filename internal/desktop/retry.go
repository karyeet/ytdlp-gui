package desktop

import (
	"time"

	"fyne.io/fyne/v2"
)

// Only the downloader's own failures are eligible. Never loop on a local
// validation, signature, sandbox, or final file publication failure.
type downloadFailure string

func (e downloadFailure) Error() string { return string(e) }

const maxRetries = 5

func (j *item) scheduleRetry(now time.Time) {
	if !j.retry || j.attempts >= maxRetries {
		return
	}
	delay := (5 * time.Second) << j.attempts
	j.attempts++
	j.retryAt = now.Add(delay).UnixMilli()
	j.state = retrying
}

func (j *item) stopRetry() {
	if j.timer != nil {
		j.timer.Stop()
		j.timer = nil
	}
}

func (w *window) armRetry(j *item) {
	due := j.retryAt
	j.timer = time.AfterFunc(time.Until(time.UnixMilli(due)), func() {
		fyne.Do(func() { w.retryReady(j, due) })
	})
}

func (w *window) retryReady(j *item, due int64) {
	// A timer callback might already be queued when a row was removed or changed.
	if w.closing || j.timer == nil || j.state != retrying || j.retryAt != due {
		return
	}
	j.timer = nil
	j.state, j.status, j.retryAt = waiting, "Queued", 0
	w.startNext()
}
