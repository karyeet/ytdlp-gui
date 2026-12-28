package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

var errEfficiency = errors.New("Efficiency requires AV1 or VP9 video. Try another quality or codec setting.")

func (d download) finishVideo(ctx context.Context, bin, dir, path string, sourceMP4 bool) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".mp4" && ext != ".mkv" {
		return "", errors.New("Expected an MP4 or MKV video in the download directory.")
	}
	tracks, err := probeMedia(ctx, bin, dir, path)
	if err != nil {
		return "", err
	}
	// Automatic also supports an audio-only source in a media container.
	if len(tracks.video) == 0 && (len(tracks.audio) == 0 || ytdlp.AutoContainer(d.Codec)) {
		return "", errors.New("Downloaded file has no video track.")
	}
	if d.Codec == "Efficiency" && !allCodecs(tracks.video, "av1", "vp9") {
		return "", errEfficiency
	}

	// yt-dlp can stage an MP4 as Matroska for subtitles, or merge
	// separate streams into MP4. The original video determines eligibility.
	preferMP4 := sourceMP4 && (d.Format == "MP4" || ytdlp.AutoContainer(d.Codec))
	// Limit MP4 to common player combinations. VP9 in MP4, for example,
	// can be muxed by FFmpeg but fails to play on some desktop players.
	mp4 := preferMP4 && allCodecs(tracks.video, "h264", "hevc", "av1") && allCodecs(tracks.audio, "aac")
	if ext == ".mp4" {
		mp4 = mp4 && allCodecs(tracks.subtitles, "mov_text")
	} else {
		// Keep styled and bitmap subtitles in Matroska.
		mp4 = mp4 && allCodecs(tracks.subtitles, "subrip")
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
