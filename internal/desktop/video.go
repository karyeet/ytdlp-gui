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
	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

var errEfficiency = errors.New("Efficiency requires AV1 or VP9 video. Try another quality or codec setting.")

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

type videoInfo struct {
	Format struct {
		Name string `json:"format_name"`
	}
	Streams []struct {
		Kind  string `json:"codec_type"`
		Codec string `json:"codec_name"`
	}
}

func (d download) finishVideo(ctx context.Context, bin, dir, path string) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if !validate.OutputPath(dir, path) || (ext != ".mp4" && ext != ".mkv") {
		return "", errors.New("Expected an MP4 or MKV video in the download directory.")
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return "", errors.New("Missing or invalid video.")
	}
	data, err := mediaTool(ctx, bin, dir, "ffprobe", "-v", "error", "-show_entries", "stream=codec_type,codec_name:format=format_name", "-of", "json", path)
	if err != nil {
		return "", fmt.Errorf("Could not inspect downloaded video: %w", err)
	}
	var info videoInfo
	container := "mp4"
	if ext == ".mkv" {
		container = "matroska"
	}
	if json.Unmarshal(data, &info) != nil || !slices.Contains(strings.Split(info.Format.Name, ","), container) {
		return "", errors.New("Unexpected video container.")
	}
	needsMKV, err := info.check(d.Codec)
	if err != nil {
		return "", err
	}
	// Automatic treats MP4 as a preference and honors an explicit MKV
	// selection. Other profiles decide independently of old queue settings.
	preferMP4 := d.Format == "MP4"
	if ytdlp.AutoContainer(d.Codec) {
		preferMP4 = d.Codec == "Compatibility" || ext == ".mp4"
	}
	target, subtitle := ".mkv", "srt"
	if preferMP4 && !needsMKV {
		target, subtitle = ".mp4", "mov_text"
	}
	if target == ext {
		return path, nil
	}
	dest := strings.TrimSuffix(path, filepath.Ext(path)) + target
	_, err = mediaTool(ctx, bin, dir, "ffmpeg", "-nostdin", "-v", "error", "-n", "-i", path,
		"-map", "0:v?", "-map", "0:a?", "-map", "0:s?", "-c", "copy", "-c:s", subtitle, dest)
	if err != nil {
		return "", fmt.Errorf("Could not remux video to %s: %w", strings.ToUpper(target[1:]), err)
	}
	return dest, nil
}

func (info videoInfo) check(mode string) (bool, error) {
	var video, audio, needsMKV bool
	for _, track := range info.Streams {
		switch track.Kind {
		case "video":
			video = true
			if mode == "Efficiency" && track.Codec != "av1" && track.Codec != "vp9" {
				return false, errEfficiency
			}
			if track.Codec != "h264" && track.Codec != "hevc" && track.Codec != "av1" {
				needsMKV = true
			}
		case "audio":
			audio = true
			if track.Codec != "aac" {
				needsMKV = true
			}
		}
	}
	// Automatic also supports an audio-only source in a media container.
	if !video && (!audio || ytdlp.AutoContainer(mode)) {
		return false, errors.New("Downloaded file has no video track.")
	}
	return needsMKV, nil
}
