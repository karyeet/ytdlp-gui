package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/karyeet/ytdlp-gui/internal/tools"
	"github.com/karyeet/ytdlp-gui/internal/validate"
)

// Run only the verified tools in the same private scratch directory and
// sandbox as the download. Never pass a remote URL to a media tool.
var mediaTool = func(ctx context.Context, bin, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, filepath.Join(bin, name+tools.ExecutableSuffix), args...)
	cmd.Dir = dir
	cmd.Env = tools.Environment(bin, dir)
	cmd.Stderr = io.Discard
	out, wait, err := startTool(ctx, cmd)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(out, 64<<10))
	out.Close()
	return data, errors.Join(readErr, wait(), ctx.Err())
}

type mediaTracks struct {
	video, audio, subtitles []string
}

func allCodecs(tracks []string, allowed ...string) bool {
	for _, codec := range tracks {
		if !slices.Contains(allowed, codec) {
			return false
		}
	}
	return true
}

// ffprobe groups related container formats under one demuxer.
var demuxers = map[string]string{
	".mp4": "mp4", ".m4a": "mp4", ".mov": "mov", ".m4v": "mp4", ".3gp": "3gp",
	".flv": "flv", ".avi": "avi", ".mpeg": "mpeg", ".mpg": "mpeg", ".ts": "mpegts",
	".mkv": "matroska", ".mka": "matroska", ".webm": "matroska", ".weba": "matroska",
	".ogg": "ogg", ".oga": "ogg", ".opus": "ogg",
	".mp3": "mp3", ".flac": "flac", ".wav": "wav", ".aac": "aac",
}

func readTracks(ctx context.Context, bin, dir, path string) (mediaTracks, error) {
	var tracks mediaTracks
	ext := strings.ToLower(filepath.Ext(path))
	if !validate.OutputPath(dir, path) || demuxers[ext] == "" {
		return tracks, errors.New("Unexpected media filename.")
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return tracks, errors.New("Missing or invalid media file.")
	}
	data, err := mediaTool(ctx, bin, dir, "ffprobe", "-v", "error", "-show_entries", "stream=codec_type,codec_name:stream_disposition=attached_pic:format=format_name", "-of", "json", path)
	if err != nil {
		return tracks, fmt.Errorf("Could not inspect media: %w", err)
	}
	var info struct {
		Format struct {
			Name string `json:"format_name"`
		}
		Streams []struct {
			Kind        string `json:"codec_type"`
			Codec       string `json:"codec_name"`
			Disposition struct {
				Attached int `json:"attached_pic"`
			}
		}
	}
	if json.Unmarshal(data, &info) != nil || !slices.Contains(strings.Split(info.Format.Name, ","), demuxers[ext]) {
		return tracks, errors.New("Media container does not match its file extension.")
	}
	for _, track := range info.Streams {
		if (track.Kind == "video" || track.Kind == "audio" || track.Kind == "subtitle") && (track.Codec == "" || track.Codec == "unknown") {
			return tracks, errors.New("Could not identify a media codec.")
		}
		switch track.Kind {
		case "video":
			if track.Disposition.Attached == 1 && (track.Codec == "mjpeg" || track.Codec == "png") {
				continue
			}
			tracks.video = append(tracks.video, track.Codec)
		case "audio":
			tracks.audio = append(tracks.audio, track.Codec)
		case "subtitle":
			tracks.subtitles = append(tracks.subtitles, track.Codec)
		case "data", "attachment": // Chapter metadata and attachments are not playback tracks.
		default:
			return tracks, errors.New("Unrecognized media track.")
		}
	}
	return tracks, nil
}

// Constrain conversions to codecs supported by our muxers. An original
// file can contain other codecs that we never need to write ourselves.
func probeMedia(ctx context.Context, bin, dir, path string) (mediaTracks, error) {
	tracks, err := readTracks(ctx, bin, dir, path)
	if err != nil {
		return tracks, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	// Accept only known Matroska mappings, plus MP4 timed text which we
	// can convert to SubRip when moving from MP4 to Matroska.
	if !allCodecs(tracks.video, "h264", "hevc", "av1", "vp8", "vp9", "mpeg1video", "mpeg2video", "mpeg4", "theora", "ffv1", "prores", "mjpeg", "dirac", "jpeg2000", "vvc") ||
		!allCodecs(tracks.audio, "aac", "alac", "ac3", "eac3", "flac", "vorbis", "opus", "mp3", "mp1", "mp2", "dts", "truehd", "mlp", "wavpack", "tta",
			"pcm_u8", "pcm_s16le", "pcm_s24le", "pcm_s32le", "pcm_f32le", "pcm_f64le", "pcm_s16be", "pcm_s24be", "pcm_s32be") ||
		!allCodecs(tracks.subtitles, "subrip", "ass", "ssa", "webvtt", "dvd_subtitle", "dvb_subtitle", "hdmv_pgs_subtitle", "text", "mov_text") ||
		(ext != ".mp4" && slices.Contains(tracks.subtitles, "mov_text")) {
		return tracks, errors.New("Cannot safely save this combination of media codecs. Try another format or quality.")
	}
	return tracks, nil
}

func (want mediaTracks) remux(ctx context.Context, bin, dir, path, target string) (string, error) {
	dest := strings.TrimSuffix(path, filepath.Ext(path)) + target
	args := []string{"-nostdin", "-v", "error", "-n", "-i", path, "-map", "0:V?", "-map", "0:a?", "-map", "0:s?", "-c", "copy"}
	// The bundled Matroska muxer does not infer its format from .mka.
	if target == ".mka" {
		args = append(args, "-f", "matroska")
	}
	want.subtitles = slices.Clone(want.subtitles)
	for i, codec := range want.subtitles {
		if target == ".mp4" {
			want.subtitles[i] = "mov_text"
		} else if codec == "mov_text" {
			want.subtitles[i] = "subrip"
		} else {
			continue
		}
		args = append(args, fmt.Sprintf("-c:s:%d", i), want.subtitles[i])
	}
	if _, err := mediaTool(ctx, bin, dir, "ffmpeg", append(args, dest)...); err != nil {
		return "", fmt.Errorf("Could not remux media to %s: %w", strings.ToUpper(target[1:]), err)
	}
	got, err := probeMedia(ctx, bin, dir, dest)
	if err != nil {
		return "", err
	}
	if !slices.Equal(got.video, want.video) || !slices.Equal(got.audio, want.audio) || !slices.Equal(got.subtitles, want.subtitles) {
		return "", errors.New("Media tracks changed during conversion. The file was not saved.")
	}
	return dest, nil
}
