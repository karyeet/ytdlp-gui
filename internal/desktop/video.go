package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

func (d download) finishVideo(ctx context.Context, bin, dir, path string, split bool) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if !split {
		// No new container is needed. Preserve the site's file even when
		// its codec pairing differs from the one we would use for a merge.
		tracks, err := readTracks(ctx, bin, dir, path)
		if err != nil {
			return "", err
		}
		if len(tracks.video) == 0 && (len(tracks.audio) == 0 || (d.Codec != "" && d.Codec != "Automatic") || (ext != ".mp4" && ext != ".mkv")) {
			return "", errors.New("Downloaded file has no video track.")
		}
		return path, nil
	}
	if ext != ".mp4" && ext != ".mkv" {
		return "", errors.New("Unexpected merged video container.")
	}
	tracks, err := probeMedia(ctx, bin, dir, path)
	if err != nil {
		return "", err
	}
	if len(tracks.video) == 0 {
		return "", errors.New("Merged file has no video track.")
	}
	// Limit MP4 to common player combinations. VP9 in MP4, for example,
	// can be muxed by FFmpeg but fails to play on some desktop players.
	mp4 := allCodecs(tracks.video, "h264", "hevc", "av1") && allCodecs(tracks.audio, "aac")
	if ext == ".mp4" {
		mp4 = mp4 && allCodecs(tracks.subtitles, "mov_text")
	} else {
		// Keep styled and bitmap subtitles in Matroska.
		mp4 = mp4 && allCodecs(tracks.subtitles, "subrip", "webvtt")
	}
	target := ".mkv"
	if mp4 {
		target = ".mp4"
	}
	if target == ext {
		return path, nil
	}
	result, err := tracks.remux(ctx, bin, dir, path, target)
	// A failed optional conversion back to MP4 leaves a verified MKV.
	// Never fall back to an incompatible MP4 or publish a cancelled job.
	if err != nil && ext == ".mkv" && ctx.Err() == nil {
		return path, nil
	}
	return result, err
}
