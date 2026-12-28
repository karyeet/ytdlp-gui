package ytdlp

import (
	"bufio"
	"encoding/json"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/karyeet/ytdlp-gui/internal/validate"
)

type Metadata struct {
	Duration string  `json:"duration_string"`
	Height   int     `json:"height"`
	FPS      float64 `json:"fps"`
	Uploader string  `json:"uploader"`
}

type Progress struct {
	Title, Status, File string
	SourceMP4           bool // Original video format, reported with the final file event.
	Meta                Metadata
	CoverPath           string
	Cover               image.Image
	Bytes               int64
	Saved               os.FileInfo
}

// ReadProgress reports individual events and returns the last downloader error.
func ReadProgress(r io.Reader, report func(Progress)) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var meter transferMeter
	var sourceMP4 bool
	var failure string
	for scanner.Scan() {
		prefix, value, _ := strings.Cut(scanner.Text(), ":")
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		switch prefix {
		case "source":
			// Only a positive MP4 identification permits MP4 output.
			sourceMP4 = strings.EqualFold(value, `"mp4"`)
		case "title", "cover", "file":
			var text string
			if json.Unmarshal([]byte(value), &text) != nil || text == "" {
				continue
			}
			switch prefix {
			case "title":
				report(Progress{Title: validate.DisplayText(text)})
			case "cover":
				report(Progress{CoverPath: text})
			case "file":
				report(Progress{File: text, SourceMP4: sourceMP4, Title: validate.DisplayText(filepath.Base(text))})
			}
		case "meta":
			var m Metadata
			if json.Unmarshal([]byte(value), &m) == nil {
				m.Uploader = validate.DisplayText(m.Uploader)
				m.Duration = validate.DisplayText(m.Duration)
				report(Progress{Meta: m})
			}
		case "transfer":
			var sample transferSample
			if json.Unmarshal([]byte(value), &sample) == nil {
				report(Progress{Status: meter.status(sample)})
			}
		case "progress":
			report(Progress{Status: validate.DisplayText(value)})
		case "ERROR":
			failure = validate.DisplayText(value)
		}
	}
	return failure, scanner.Err()
}
