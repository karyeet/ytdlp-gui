package main

import (
	"context"
	"errors"
	"image"
	"os"
)

type state int

const (
	waiting state = iota
	active
	completed
	canceled
	failed
)

type item struct {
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
		i.state, i.status = canceled, "Canceled"
	case err != nil:
		i.state, i.status = failed, err.Error()
	default:
		i.state, i.status = completed, "Saved"
	}
}

type queue []*item

func (q queue) next() *item {
	var first *item
	for _, i := range q {
		if i.state == active {
			return nil
		}
		if i.state == waiting && first == nil {
			first = i
		}
	}
	return first
}

func (q queue) busy() bool {
	for _, i := range q {
		if i.state == active || i.state == waiting {
			return true
		}
	}
	return false
}
