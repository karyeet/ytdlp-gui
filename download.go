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
var videoFormats = []string{"MP4", "MKV"}
var audioFormats = []string{"Original", "MP3", "M4A"}

type download struct {
	link, folder, media, quality, format string
	subtitles                            string // Comma-separated language tags, empty for no subtitles.
}

func unsafeRune(r rune) bool {
	// Exclude controls, line breaks and bidirectional formatting overrides.
	return unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

func displayText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 1024 {
			b.WriteRune('\u2026')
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

func (d download) arguments(ffmpeg string) ([]string, error) {
	formats := videoFormats
	if d.media == "Audio" {
		formats = audioFormats
	}
	if !validLink(d.link) || !localPath(d.folder) || !slices.Contains(mediaTypes, d.media) || !slices.Contains(qualities, d.quality) || !slices.Contains(formats, d.format) {
		return nil, errors.New("Invalid URL, output folder or download options.")
	}
	args := []string{
		"--ignore-config", "--no-plugin-dirs", "--windows-filenames", "--no-playlist", "--playlist-items", "1", "--no-simulate", "--no-overwrites", "--continue", "--part",
		"--encoding", "utf-8", "--newline", "--progress", "--progress-delta", "0.25", "--color", "never",
		"--print", "before_dl:title:%(title)j",
		"--print", "before_dl:meta:%(.{duration_string,height,fps,uploader})j",
		"--print", "after_move:file:%(filepath)j",
		"--progress-template", "download:transfer:%(progress.{filename,status,downloaded_bytes,total_bytes,total_bytes_estimate,speed,elapsed})j",
		"--paths", ".", "--output", "%(title).160B [%(id)s].%(ext)s",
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
		if ffmpeg == "" {
			return nil, errors.New("Video downloads require the bundled FFmpeg.")
		}
		if d.quality != "Best" {
			cap := "[height<=" + strings.TrimSuffix(d.quality, "p") + "]"
			args = append(args, "-f", "bv*"+cap+"+ba/b"+cap)
		}
		format := strings.ToLower(d.format)
		args = append(args, "--merge-output-format", format, "--remux-video", format)
		if d.subtitles != "" {
			langs, err := languageSelector(d.subtitles)
			if err != nil {
				return nil, err
			}
			args = append(args, "--embed-subs", "--sub-langs", langs, "--sub-format", "srt/vtt/ass/ttml/best", "--convert-subs", "srt")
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
	saved               os.FileInfo
}

func readProgress(r io.Reader, report func(progress)) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var meter transferMeter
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
		case "transfer":
			var sample transferSample
			if json.Unmarshal([]byte(value), &sample) == nil {
				report(progress{status: meter.status(sample)})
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

// The downloader and every child get a small, explicit environment. In
// particular, never forward credentials, proxy URLs or runtime search paths.
var toolEnvironment = cleanEnvironment
var downloaderCommand = func(ctx context.Context, work, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = work
	return cmd
}

func cleanEnvironment(bin, work string) []string {
	env := []string{"PATH=" + bin, "HOME=" + work, "TEMP=" + work, "TMP=" + work, "TMPDIR=" + work,
		"USERPROFILE=" + work, "APPDATA=" + work, "LOCALAPPDATA=" + work, "DENO_DIR=" + work,
		"DENO_NO_UPDATE_CHECK=1", "DENO_NO_PROMPT=1", "LANG=C.UTF-8"}
	env = platformEnvironment(env)
	return env
}

func (d download) run(ctx context.Context, report func(progress)) error {
	return d.runWithWork(ctx, "", report)
}

func (d download) runWithWork(ctx context.Context, work string, report func(progress)) error {
	tools, err := prepareTools(ctx, d.folder)
	if err != nil {
		return err
	}
	if !localPath(d.folder) {
		return errors.New("Invalid destination folder.")
	}
	if err := os.MkdirAll(d.folder, 0755); err != nil {
		return err
	}
	// A child reports its physical working directory (e.g. /private/var on macOS).
	// Resolve only the trusted temp root, never a child-supplied output path.
	parent, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return err
	}
	base, err := os.MkdirTemp(parent, "ytdlp-gui-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(base)
	if work == "" {
		return d.runIn(ctx, tools, base, report)
	}
	if inside(filepath.Dir(work), d.folder) {
		return errors.New("Choose a destination outside the partial download cache.")
	}
	if err := prepareWork(work); err != nil {
		return err
	}
	err = d.execute(ctx, tools, base, work, report)
	if err == nil {
		_ = os.RemoveAll(work)
	} else {
		_ = trimWork(work)
	}
	return err
}
func (d download) runIn(ctx context.Context, tools toolset, base string, report func(progress)) error {
	work := filepath.Join(base, "work")
	if err := os.Mkdir(work, 0700); err != nil {
		return err
	}
	return d.execute(ctx, tools, base, work, report)
}
func (d download) execute(ctx context.Context, tools toolset, base, work string, report func(progress)) error {
	tools, err := stageTools(tools, base)
	if err != nil {
		return err
	}
	staged := d
	staged.folder = work
	args, err := staged.arguments(tools.ffmpeg)
	if err != nil {
		return err
	}
	args = append([]string{"--write-thumbnail", "--print", "before_dl:cover:%(thumbnails.-1.filepath)j", "--output", "thumbnail:cover.%(ext)s",
		"--no-cache-dir", "--no-remote-components", "--no-js-runtimes", "--js-runtimes", "deno:" + tools.deno}, args...)
	cmd := downloaderCommand(ctx, work, tools.ytdlp, args...)
	cmd.Env = toolEnvironment(filepath.Dir(tools.deno), work)
	return d.runCommand(ctx, cmd, work, report)
}

// Never trust an output name from the child's progress stream. Copy into a
// new file so executable bits, links and child-specific ACLs stay in scratch.
func publishMedia(work, folder, path string) (progress, error) {
	var p progress
	if !outputPath(work, path) {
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
func copyMedia(folder, path string, info os.FileInfo) (progress, error) {
	var p progress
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
	p = progress{title: name, file: dest, bytes: n}
	if saved, err := os.Lstat(dest); err == nil && os.SameFile(written, saved) && saved.Size() == n {
		p.saved = saved
	}
	return p, nil
}

func (d download) runCommand(ctx context.Context, cmd *exec.Cmd, dir string, report func(progress)) error {
	output, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer output.Close()
	var diag diagnostics
	cmd.Stderr = &diag
	wait, err := startTool(ctx, cmd)
	if err != nil {
		cmd.Stdout.(*os.File).Close()
		return fmt.Errorf("Download sandbox: %w", err)
	}
	var result string
	files := 0
	haveCover := false
	failure, readErr := readProgress(output, func(p progress) {
		if p.file != "" {
			files++
			result = p.file
			p.file, p.title = "", ""
		}
		if filepath.IsLocal(p.coverPath) {
			p.coverPath = filepath.Join(dir, p.coverPath)
		}
		if p.coverPath != "" && outputPath(dir, p.coverPath) {
			p.cover = decodeCover(p.coverPath)
			haveCover = p.cover != nil
		}
		if !haveCover && (p.coverPath != "" || files != 0 || p.meta != (metadata{})) {
			p.cover = loadCover(dir)
			haveCover = p.cover != nil
		}
		report(p)
	})
	if readErr != nil {
		output.Close()
	}
	err = wait()
	if msg := diag.message(); msg != "" {
		failure = msg
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case readErr != nil:
		return readErr
	case err != nil && failure != "":
		return downloadFailure(failure)
	case err != nil:
		return downloadFailure("yt-dlp: " + err.Error())
	case files != 1:
		return errors.New("Expected one completed download.")
	case d.media == "Video" && !strings.EqualFold(filepath.Ext(result), "."+d.format):
		return fmt.Errorf("Expected %s video. The file was not saved.", d.format)
	}
	saved, err := publishMedia(dir, d.folder, result)
	if err == nil {
		report(saved)
	}
	return err
}
