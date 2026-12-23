package main

import (
	"context"
	"errors"
	"image"
	"os"
	"time"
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
	meta                metadata
	cover               image.Image
	bytes               int64
	saved               os.FileInfo
}

func (i *item) update(p progress) {
	if p.meta != (metadata{}) {
		i.meta = p.meta
	}
	if p.cover != nil {
		i.cover = p.cover
		i.thumbnail = nil
	}
	if p.title != "" && (p.file == "" || i.title == "" || i.title == i.link) {
		i.title = p.title
	}
	if p.status != "" {
		i.status = p.status
	}
	if p.file != "" {
		i.file = p.file
		i.bytes = p.bytes
		i.saved = p.saved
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
