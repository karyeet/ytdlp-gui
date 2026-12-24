package desktop

import (
	"context"
	"errors"
	"image"
	"os"
	"time"

	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

type state int

const (
	waiting state = iota
	active
	completed
	canceled
	failed
	paused
	retrying
)

type item struct {
	retry     bool
	attempts  int
	retryAt   int64
	timer     *time.Timer
	id        string
	thumbnail []byte
	identity  string
	download
	state               state
	title, status, file string
	cancel              context.CancelFunc
	meta                ytdlp.Metadata
	cover               image.Image
	bytes               int64
	saved               os.FileInfo
}

func (i *item) update(p ytdlp.Progress) {
	if p.Meta != (ytdlp.Metadata{}) {
		i.meta = p.Meta
	}
	if p.Cover != nil {
		i.cover = p.Cover
		i.thumbnail = nil
	}
	if p.Title != "" && (p.File == "" || i.title == "" || i.title == i.Link) {
		i.title = p.Title
	}
	if p.Status != "" {
		i.status = p.Status
	}
	if p.File != "" {
		i.file = p.File
		i.bytes = p.Bytes
		i.saved = p.Saved
	}
}

func (i *item) finish(err error) {
	i.cancel()
	i.cancel = nil
	switch {
	case errors.Is(err, context.Canceled):
		i.state, i.status = paused, "Paused"
	case err != nil:
		i.state, i.status = failed, err.Error()
	default:
		i.state, i.status = completed, "Saved"
	}
}

type queue []*item

func (q queue) running() int {
	count := 0
	for _, j := range q {
		if j.state == active {
			count++
		}
	}
	return count
}

func (q queue) next(limit int) *item {
	if q.running() < limit {
		for _, j := range q {
			if j.state == waiting {
				return j
			}
		}
	}
	return nil
}

func (q queue) busy() bool {
	for _, i := range q {
		if i.state == active || i.state == waiting || i.state == retrying {
			return true
		}
	}
	return false
}
