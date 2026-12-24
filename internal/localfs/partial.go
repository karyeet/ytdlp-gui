package localfs

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

// Never reuse old executables, links, runtime caches or half-written
// postprocessing output. Keep yt-dlp's partial media and fragment state.
var resumable = regexp.MustCompile(`(?i)(\.part(-Frag[0-9]+)?|\.ytdl|\.f[0-9a-z_-]+\.(mp4|webm|m4a|mkv|opus|ogg|mp3))$`)

func PrepareWork(work string) error {
	if err := os.Mkdir(work, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	return TrimWork(work)
}

func TrimWork(work string) error {
	info, err := os.Lstat(work)
	if err != nil || !info.IsDir() {
		return errors.New("Invalid partial download directory.")
	}
	entries, err := os.ReadDir(work)
	for _, e := range entries {
		if e.Type().IsRegular() && resumable.MatchString(e.Name()) {
			continue
		}
		err = errors.Join(err, os.RemoveAll(filepath.Join(work, e.Name())))
	}
	return err
}
