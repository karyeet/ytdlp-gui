package desktop

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/karyeet/ytdlp-gui/internal/validate"
	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

// Never trust an output name from the child's progress stream. Copy into a
// new file so executable bits, links and child-specific ACLs stay in scratch.
func publishMedia(work, folder, path string) (ytdlp.Progress, error) {
	var p ytdlp.Progress
	if !validate.OutputPath(work, path) {
		return p, errors.New("Invalid download path.")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".webm", ".mkv", ".mov", ".flv", ".avi", ".mpeg", ".mpg", ".ts", ".3gp", ".m4a", ".mp3", ".aac", ".ogg", ".oga", ".opus", ".wav", ".flac", ".mka", ".weba":
	default:
		return p, errors.New("Unsupported download type.")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return p, errors.New("Missing or invalid download.")
	}
	return copyMedia(folder, path, info)
}

func copyMedia(folder, path string, info os.FileInfo) (ytdlp.Progress, error) {
	var p ytdlp.Progress
	in, err := os.Open(path)
	if err != nil {
		return p, err
	}
	defer in.Close()
	current, err := in.Stat()
	if err != nil || !os.SameFile(info, current) {
		return p, errors.New("Download changed.")
	}
	// Reserve the name atomically. Concurrent jobs can finish with the same title.
	name := filepath.Base(path)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	var out *os.File
	for n := 1; ; n++ {
		out, err = os.OpenFile(filepath.Join(folder, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if !errors.Is(err, os.ErrExist) {
			break
		}
		name = stem + "-" + strconv.Itoa(n) + ext
	}
	if err != nil {
		return p, err
	}
	dest := out.Name()
	n, copyErr := io.CopyN(out, in, info.Size())
	written, _ := out.Stat()
	closeErr := out.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		os.Remove(dest)
		return p, err
	}
	// Only offer deletion for a file we created. Compare against the open
	// handle and record the final timestamp after Windows closes the writer.
	p = ytdlp.Progress{Title: name, File: dest, Bytes: n}
	if saved, err := os.Lstat(dest); err == nil && os.SameFile(written, saved) && saved.Size() == n {
		p.Saved = saved
	}
	return p, nil
}
