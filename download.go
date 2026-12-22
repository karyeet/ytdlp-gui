package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

var mediaTypes = []string{"Video", "Audio"}
var qualities = []string{"Best", "2160p", "1440p", "1080p", "720p", "480p", "360p"}
var videoFormats = []string{"Auto", "MP4", "MKV"}
var audioFormats = []string{"Original", "MP3", "M4A"}

type download struct {
	link, folder, media, quality, format string
}

func validLink(link string) bool {
	u, err := url.ParseRequestURI(link)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") &&
		u.Hostname() != "" && u.User == nil && !strings.ContainsAny(link, " \t\r\n")
}

// Prefer tools explicitly placed beside the GUI over tools on PATH.
func findTool(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if self, err := os.Executable(); err == nil {
		path := filepath.Join(filepath.Dir(self), name)
		if _, err := exec.LookPath(path); err == nil {
			return path
		}
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return path
}

func (d download) arguments(ffmpeg string) ([]string, error) {
	args := []string{
		"--ignore-config", "--no-playlist", "--playlist-items", "1", "--no-simulate", "--no-overwrites",
		"--encoding", "utf-8", "--newline", "--progress", "--progress-delta", "0.25", "--color", "never",
		"--print", "before_dl:title:%(title)s",
		"--print", "before_dl:meta:%(.{duration_string,height,fps,uploader})j",
		"--print", "after_move:file:%(filepath)s",
		"--progress-template", "download:progress:%(progress._percent_str)s | %(progress._speed_str)s | ETA %(progress._eta_str)s",
		"--paths", d.folder, "--output", "%(title).160B [%(id)s].%(ext)s",
	}
	if ffmpeg != "" {
		args = append(args, "--ffmpeg-location", ffmpeg)
	}
	if d.media == "Audio" {
		if d.format == "Original" {
			args = append(args, "-f", "bestaudio")
		} else {
			if ffmpeg == "" {
				return nil, errors.New("Audio conversion requires FFmpeg. Choose Original or install FFmpeg.")
			}
			args = append(args, "-f", "bestaudio/best", "-x", "--audio-format", strings.ToLower(d.format))
		}
	} else {
		if d.quality != "Best" {
			cap := "[height<=" + strings.TrimSuffix(d.quality, "p") + "]"
			selector := "b" + cap
			if ffmpeg != "" {
				selector = "bv*" + cap + "+ba/" + selector
			}
			args = append(args, "-f", selector)
		}
		if d.format != "Auto" {
			if ffmpeg == "" {
				return nil, errors.New("Choosing a video container requires FFmpeg. Choose Auto or install FFmpeg.")
			}
			format := strings.ToLower(d.format)
			args = append(args, "--merge-output-format", format, "--remux-video", format)
		}
	}
	return append(args, "--", d.link), nil
}

type progress struct {
	title, status, file string
	meta                metadata
	coverPath           string
	cover               image.Image
	bytes               int64
}

func readProgress(r io.Reader, report func(progress)) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var failure string
	for scanner.Scan() {
		prefix, value, _ := strings.Cut(scanner.Text(), ":")
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		switch prefix {
		case "title":
			report(progress{title: value})
		case "cover":
			var path string
			if json.Unmarshal([]byte(value), &path) == nil && path != "" {
				report(progress{coverPath: path})
			}
		case "meta":
			var m metadata
			if json.Unmarshal([]byte(value), &m) == nil {
				report(progress{meta: m})
			}
		case "progress":
			report(progress{status: value})
		case "file":
			report(progress{file: value, title: filepath.Base(value)})
		case "ERROR":
			failure = value
		}
	}
	return failure, scanner.Err()
}

func (d download) run(ctx context.Context, report func(progress)) error {
	executable := findTool("yt-dlp")
	if executable == "" {
		return errors.New("yt-dlp is missing. Place it beside the app or add it to PATH.")
	}
	args, err := d.arguments(findTool("ffmpeg"))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(d.folder, 0755); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "ytdlp-gui-")
	if err == nil {
		defer os.RemoveAll(dir)
		args = append([]string{"--write-thumbnail", "--print", "before_dl:cover:%(thumbnails.-1.filepath)j", "--output", "thumbnail:" + filepath.Join(dir, "cover.%(ext)s")}, args...)
	}
	cmd := exec.CommandContext(ctx, executable, args...)
	configureProcess(cmd)
	output, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	haveCover := false
	failure, readErr := readProgress(output, func(p progress) {
		if p.file != "" {
			if info, err := os.Stat(p.file); err == nil {
				p.bytes = info.Size()
			}
		}
		// yt-dlp stages the thumbnail next to the video before moving it.
		if dir != "" && p.coverPath != "" && filepath.Dir(p.coverPath) == filepath.Clean(d.folder) {
			p.cover = decodeCover(p.coverPath)
			haveCover = p.cover != nil
		}
		if dir != "" && !haveCover && (p.file != "" || p.meta != (metadata{})) {
			p.cover = loadCover(dir)
			haveCover = p.cover != nil
		}
		report(p)
	})
	if readErr != nil {
		_ = output.Close()
	}
	err = cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case readErr != nil:
		return readErr
	case err != nil && failure != "":
		return errors.New(failure)
	case err != nil:
		return fmt.Errorf("yt-dlp: %w", err)
	default:
		return nil
	}
}
