package desktop

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"

	"fyne.io/fyne/v2/dialog"

	"github.com/karyeet/ytdlp-gui/internal/localfs"
	"github.com/karyeet/ytdlp-gui/internal/validate"
	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

var jobID = regexp.MustCompile("^[a-f0-9]{32}$")

func newID() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

type queueStore struct {
	path, partials string
	lock           *os.File
}

// Only one process may change the queue or reuse its partial files.
func openQueue(config, cache string) (*queueStore, error) {
	if !validate.LocalPath(config) || !validate.LocalPath(cache) {
		return nil, errors.New("Queue storage unavailable.")
	}
	dir := filepath.Join(config, "ytdlp-gui")
	partials := filepath.Join(cache, "ytdlp-gui", "partials")
	for _, path := range []string{dir, filepath.Dir(partials), partials} {
		resolved, err := localfs.QueueDir(path)
		if err != nil {
			return nil, err
		}
		if path == partials {
			partials = resolved
		}
	}
	lock, err := os.OpenFile(filepath.Join(dir, "queue.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockQueue(lock); err != nil {
		lock.Close()
		return nil, errors.New("Cannot lock the download queue. Close other windows and reopen the app to use the saved queue.")
	}
	return &queueStore{filepath.Join(dir, "queue.json"), partials, lock}, nil
}

func (s *queueStore) work(id string) string {
	return filepath.Join(s.partials, id)
}

func (w *window) discard(j *item) {
	j.stopRetry()
	if w.store != nil && jobID.MatchString(j.id) {
		if err := os.RemoveAll(w.store.work(j.id)); err != nil {
			dialog.ShowError(err, w.win)
		}
	}
}

type savedQueue struct {
	Limit int
	Jobs  []savedItem
}

type savedItem struct {
	Retry                                               bool
	Attempts                                            int
	RetryAt                                             int64
	ID, Link, Folder, Media, Quality, Format, Subtitles string
	Codec                                               string `json:",omitempty"`
	State                                               state
	Title, Status, File, Identity                       string
	Bytes                                               int64
	Meta                                                ytdlp.Metadata
	Thumbnail                                           []byte
}

// Record identity while the file can still be compared to the one we wrote.
// Size and modification time alone don't distinguish a replacement.
func fileIdentity(path string, expected os.FileInfo) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	cur, err := f.Stat()
	id := platformID(f, expected)
	if err != nil || id == "" || !os.SameFile(expected, cur) {
		return ""
	}
	return fmt.Sprintf("%s/%d/%d", id, expected.Size(), expected.ModTime().UnixNano())
}

func (w *window) saveQueue() {
	if w.store == nil {
		return
	}
	q := savedQueue{Limit: w.parallel.limit}
	for _, j := range w.jobs {
		if j.saved != nil && j.identity == "" {
			j.identity = fileIdentity(j.file, j.saved)
		}
		if j.cover != nil && j.thumbnail == nil {
			var buf bytes.Buffer
			_ = jpeg.Encode(&buf, j.cover, nil)
			j.thumbnail = buf.Bytes()
		}
		q.Jobs = append(q.Jobs, savedItem{
			Retry: j.retry, Attempts: j.attempts, RetryAt: j.retryAt,
			ID: j.id, Link: j.Link, Folder: storedPath(j.Folder), Media: j.Media, Quality: j.Quality, Format: j.Format, Subtitles: j.Subtitles, Codec: j.Codec,
			State: j.state, Title: j.title, Status: j.status, File: storedPath(j.file), Identity: j.identity, Bytes: j.bytes, Meta: j.meta, Thumbnail: j.thumbnail,
		})
	}
	data, err := json.Marshal(q)
	if err != nil || !localfs.ReplaceFile(w.store.path, data, 0600) {
		dialog.ShowError(errors.New("Could not save the download queue. Check free space and folder permissions."), w.win)
	}
}

func (s *queueStore) load() (queue, int, error) {
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return nil, 1, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var q savedQueue
	invalid := errors.New("Invalid saved download queue. The original file has been preserved.")
	if json.Unmarshal(data, &q) != nil || q.Limit < 1 {
		return nil, 0, invalid
	}
	var jobs queue
	seen := map[string]bool{}
	for _, v := range q.Jobs {
		v.Folder, v.File = restorePath(v.Folder), restorePath(v.File)
		d := download{Link: v.Link, Folder: v.Folder, Media: v.Media, Quality: v.Quality,
			Format: v.Format, Subtitles: v.Subtitles, Codec: v.Codec}
		if _, err := ytdlp.Request(d).Arguments("ffmpeg"); err != nil || !jobID.MatchString(v.ID) || seen[v.ID] || v.State < waiting || v.State > retrying || v.Attempts < 0 || v.Attempts > maxRetries ||
			(v.State == retrying && (!v.Retry || v.Attempts == 0 || v.RetryAt <= 0)) ||
			(v.State == completed && !validate.OutputPath(d.Folder, v.File)) {
			return nil, 0, invalid
		}
		if d.Media == "Video" {
			d.Format = "Auto"
		}
		seen[v.ID] = true
		j := &item{retry: v.Retry, attempts: v.Attempts, retryAt: v.RetryAt, id: v.ID, download: d, state: v.State, title: validate.DisplayText(v.Title), status: validate.DisplayText(v.Status), meta: v.Meta, thumbnail: v.Thumbnail}
		if len(v.Thumbnail) > 0 {
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(v.Thumbnail))
			if err == nil && cfg.Width <= 192 && cfg.Height <= 108 {
				j.cover, _ = jpeg.Decode(bytes.NewReader(v.Thumbnail))
			}
		}
		switch j.state {
		case completed:
			j.file, j.bytes, j.identity = v.File, v.Bytes, v.Identity
			if info, err := os.Lstat(j.file); err == nil && info.Mode().IsRegular() && v.Identity != "" && fileIdentity(j.file, info) == v.Identity {
				j.saved = info
			} else {
				j.status = "File missing or changed"
			}
		case active, waiting:
			j.state, j.status = waiting, "Queued"
		}
		jobs = append(jobs, j)
	}
	return jobs, q.Limit, nil
}

func (w *window) restoreQueue() {
	jobs, limit, err := w.store.load()
	if err != nil {
		w.store = nil
		dialog.ShowError(err, w.win)
		return
	}
	w.parallel.setLimit(limit)
	w.jobs = jobs
	w.refresh()
	if w.jobs.busy() {
		dialog.ShowConfirm("Resume downloads?", "Continue the unfinished queue? Sources without resume support will restart from the beginning.", func(ok bool) {
			if !ok {
				for _, j := range w.jobs {
					if j.state == waiting || j.state == retrying {
						j.state, j.status = paused, "Paused"
					}
				}
			}
			w.startNext()
		}, w.win)
	}
}
