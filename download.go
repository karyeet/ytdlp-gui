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
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var mediaTypes = []string{"Video", "Audio"}
var qualities = []string{"Best", "2160p", "1440p", "1080p", "720p", "480p", "360p"}
var videoFormats = []string{"Auto", "MP4", "MKV"}
var audioFormats = []string{"Original", "MP3", "M4A"}

type download struct {
	link, folder, media, quality, format string
}

func unsafeRune(r rune) bool {
	// Exclude controls, line breaks and bidirectional formatting overrides.
	return unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

func displayText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 1024 {
			b.WriteRune('…')
			break
		}
		if unsafeRune(r) {
			r = ' '
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func validLink(link string) bool {
	if len(link) > 16<<10 || strings.ContainsAny(link, "\\\"<>") || strings.IndexFunc(link, unicode.IsSpace) >= 0 {
		return false
	}
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return false
		}
	}
	// Check escaped controls too, but preserve the original URL as a single argument.
	decoded, err := url.PathUnescape(link)
	return err == nil && utf8.ValidString(decoded) && strings.IndexFunc(decoded, unsafeRune) < 0
}

func localPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path &&
		!strings.HasPrefix(filepath.ToSlash(path), "//") && !strings.HasPrefix(path, `\\`) &&
		utf8.ValidString(path) && strings.IndexFunc(path, unsafeRune) < 0
}

func outputPath(folder, path string) bool {
	return localPath(path) && filepath.Dir(path) == folder && filepath.IsLocal(filepath.Base(path)) && !strings.Contains(filepath.Base(path), ":")
}

// Prefer tools explicitly placed beside the GUI over tools on PATH.
func findTool(name string) string {
	name += executableSuffix
	if self, err := os.Executable(); err == nil {
		path := filepath.Join(filepath.Dir(self), name)
		if _, err := exec.LookPath(path); err == nil {
			return path
		}
	}
	path, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(path) {
		return ""
	}
	return path
}

func (d download) arguments(ffmpeg string) ([]string, error) {
	formats := videoFormats
	if d.media == "Audio" {
		formats = audioFormats
	}
	if !validLink(d.link) || !localPath(d.folder) || !slices.Contains(mediaTypes, d.media) || !slices.Contains(qualities, d.quality) || !slices.Contains(formats, d.format) {
		return nil, errors.New("Invalid URL, output folder or download options.")
	}
	args := []string{
		"--ignore-config", "--no-plugin-dirs", "--windows-filenames", "--no-playlist", "--playlist-items", "1", "--no-simulate", "--no-overwrites",
		"--encoding", "utf-8", "--newline", "--progress", "--progress-delta", "0.25", "--color", "never",
		"--print", "before_dl:title:%(title)j",
		"--print", "before_dl:meta:%(.{duration_string,height,fps,uploader})j",
		"--print", "after_move:file:%(filepath)j",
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
		case "title", "cover", "file":
			var text string
			if json.Unmarshal([]byte(value), &text) != nil || text == "" {
				continue
			}
			switch prefix {
			case "title":
				report(progress{title: displayText(text)})
			case "cover":
				report(progress{coverPath: text})
			case "file":
				report(progress{file: text, title: displayText(filepath.Base(text))})
			}
		case "meta":
			var m metadata
			if json.Unmarshal([]byte(value), &m) == nil {
				m.Uploader = displayText(m.Uploader)
				m.Duration = displayText(m.Duration)
				report(progress{meta: m})
			}
		case "progress":
			report(progress{status: displayText(value)})
		case "ERROR":
			failure = displayText(value)
		}
	}
	return failure, scanner.Err()
}

// Keep stderr diagnostics separate from the structured stdout protocol.
type diagnostics struct{ tail []byte }

func (d *diagnostics) Write(p []byte) (int, error) {
	const limit = 8192
	n := len(p)
	if n >= limit {
		d.tail = d.tail[:0]
		p = p[n-limit:]
	}
	d.tail = append(d.tail, p...)
	if len(d.tail) > limit {
		d.tail = d.tail[len(d.tail)-limit:]
	}
	return n, nil
}
func (d diagnostics) message() string {
	_, msg, ok := strings.Cut(string(d.tail), "ERROR:")
	if !ok {
		return ""
	}
	return displayText(msg)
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
	return d.runCommand(ctx, cmd, dir, report)
}

func (d download) runCommand(ctx context.Context, cmd *exec.Cmd, dir string, report func(progress)) error {
	configureProcess(cmd)
	output, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var diag diagnostics
	cmd.Stderr = &diag
	cmd.Dir = filepath.Dir(cmd.Path)
	if err := cmd.Start(); err != nil {
		return err
	}
	haveCover := false
	failure, readErr := readProgress(output, func(p progress) {
		if p.file != "" {
			if !outputPath(d.folder, p.file) {
				return
			}
			info, err := os.Lstat(p.file)
			if err != nil || !info.Mode().IsRegular() {
				return
			}
			p.bytes = info.Size()
		}
		// yt-dlp stages the thumbnail next to the video before moving it.
		if dir != "" && p.coverPath != "" && outputPath(d.folder, p.coverPath) {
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
	if msg := diag.message(); msg != "" {
		failure = msg
	}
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
