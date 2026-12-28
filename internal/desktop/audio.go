package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func (d download) finishAudio(ctx context.Context, bin, dir, path string) (string, error) {
	tracks, err := probeMedia(ctx, bin, dir, path)
	if err != nil {
		return "", err
	}
	if len(tracks.audio) == 0 || len(tracks.video) != 0 || len(tracks.subtitles) != 0 {
		return "", errors.New("Expected an audio-only file.")
	}
	ext := strings.ToLower(filepath.Ext(path))
	compatible := audioFits(ext, tracks.audio)
	format := ytdlp.Request(d).AudioOutput()
	if format != "Original" && (ext != "."+strings.ToLower(format) || !compatible) {
		return "", errors.New("Audio does not match the requested format.")
	}
	if compatible {
		return path, nil
	}
	// Original preserves every audio stream without transcoding.
	return tracks.remux(ctx, bin, dir, path, ".mka")
}

func audioFits(ext string, audio []string) bool {
	switch ext {
	case ".mka", ".mkv":
		return true
	case ".mp4", ".m4a":
		return allCodecs(audio, "aac", "alac")
	case ".webm", ".weba":
		return allCodecs(audio, "opus", "vorbis")
	case ".ogg", ".oga":
		return allCodecs(audio, "opus", "vorbis", "flac")
	case ".wav":
		return allCodecs(audio, "pcm_u8", "pcm_s16le", "pcm_s24le", "pcm_s32le", "pcm_f32le", "pcm_f64le")
	default:
		return allCodecs(audio, ext[1:])
	}
}
