// Package tools verifies, updates and sandboxes the bundled executables.
package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/karyeet/ytdlp-gui/internal/validate"
)

type Paths struct{ YTDLP, Deno, FFmpeg string }

func matches(path, digest string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 512<<20 {
		return false
	}
	return matchesRegular(path, info, digest)
}

func matchesRegular(path string, info os.FileInfo, digest string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	cur, err := f.Stat()
	hash := sha256.New()
	n, copyErr := io.Copy(hash, io.LimitReader(f, info.Size()+1))
	return err == nil && os.SameFile(info, cur) && copyErr == nil && n == info.Size() && hex.EncodeToString(hash.Sum(nil)) == digest
}

func BundledName(name string) string {
	if name == "yt-dlp" {
		return name + DownloaderSuffix
	}
	return name + ExecutableSuffix
}

func VerifyBundle(dir, folder, hashes string) (Paths, error) {
	sums := strings.Split(hashes, ",")
	info, err := os.Lstat(dir)
	if len(sums) != 4 || err != nil || !info.IsDir() || !validate.LocalPath(dir) {
		return Paths{}, errors.New("Verified tool bundle missing. Extract the complete application archive.")
	}
	if validate.Inside(dir, folder) {
		return Paths{}, errors.New("Choose a destination outside the tools directory.")
	}
	var paths [4]string
	for i, name := range []string{"yt-dlp", "deno", "ffmpeg", "ffprobe"} {
		paths[i] = filepath.Join(dir, BundledName(name))
		if !matches(paths[i], sums[i]) {
			return Paths{}, errors.New(name + " failed verification. Extract a fresh application archive.")
		}
	}
	return Paths{paths[0], paths[1], paths[2]}, nil
}

// Prepare verifies the shipped tools before considering a signed yt-dlp update.
func Prepare(ctx context.Context, folder, bundleDir, packagedHashes string) (Paths, error) {
	tools, err := VerifyBundle(bundleDir, folder, packagedHashes)
	if err != nil {
		return Paths{}, err
	}
	return withUpdates(ctx, tools, folder)
}
