package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/karyeet/ytdlp-gui/internal/localfs"
	"github.com/karyeet/ytdlp-gui/internal/tools"
	"github.com/karyeet/ytdlp-gui/internal/validate"
	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

// A download runs one validated request and publishes its result to the queue.
type download ytdlp.Request

// Injected at packaging time in the order yt-dlp, Deno, FFmpeg, ffprobe.
var packagedHashes string
var prepareTools = func(ctx context.Context, folder string) (tools.Paths, error) {
	return tools.Prepare(ctx, folder, bundleDir, packagedHashes)
}

var applicationPath, _ = os.Executable()
var bundleDir = filepath.Join(filepath.Dir(applicationPath), "tools")

// The downloader and every child get a small, explicit environment. In
// particular, never forward credentials, proxy URLs or runtime search paths.
var toolEnvironment = tools.Environment
var downloaderCommand = func(ctx context.Context, work, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = work
	return cmd
}

func (d download) run(ctx context.Context, report func(ytdlp.Progress)) error {
	return d.runWithWork(ctx, "", report)
}

func (d download) runWithWork(ctx context.Context, work string, report func(ytdlp.Progress)) error {
	paths, err := prepareTools(ctx, d.Folder)
	if err != nil {
		return err
	}
	if !validate.LocalPath(d.Folder) {
		return errors.New("Invalid destination folder.")
	}
	if err := os.MkdirAll(d.Folder, 0755); err != nil {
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
		return d.runIn(ctx, paths, base, report)
	}
	if validate.Inside(filepath.Dir(work), d.Folder) {
		return errors.New("Choose a destination outside the partial download cache.")
	}
	if err := localfs.PrepareWork(work); err != nil {
		return err
	}
	err = d.execute(ctx, paths, base, work, report)
	if err == nil {
		_ = os.RemoveAll(work)
	} else {
		_ = localfs.TrimWork(work)
	}
	return err
}

func (d download) runIn(ctx context.Context, paths tools.Paths, base string, report func(ytdlp.Progress)) error {
	work := filepath.Join(base, "work")
	if err := os.Mkdir(work, 0700); err != nil {
		return err
	}
	return d.execute(ctx, paths, base, work, report)
}

func (d download) execute(ctx context.Context, paths tools.Paths, base, work string, report func(ytdlp.Progress)) error {
	paths, err := tools.Stage(paths, base)
	if err != nil {
		return err
	}
	staged := ytdlp.Request(d)
	staged.Folder = work
	args, err := staged.Arguments(paths.FFmpeg)
	if err != nil {
		return err
	}
	args = append([]string{"--write-thumbnail", "--print", "before_dl:cover:%(thumbnails.-1.filepath)j", "--output", "thumbnail:cover.%(ext)s",
		"--no-cache-dir", "--no-remote-components", "--no-js-runtimes", "--js-runtimes", "deno:" + paths.Deno}, args...)
	cmd := downloaderCommand(ctx, work, paths.YTDLP, args...)
	cmd.Env = toolEnvironment(filepath.Dir(paths.Deno), work)
	return d.runCommand(ctx, cmd, filepath.Dir(paths.FFmpeg), work, report)
}

func (d download) runCommand(ctx context.Context, cmd *exec.Cmd, bin, dir string, report func(ytdlp.Progress)) error {
	var diag tools.Diagnostics
	cmd.Stderr = &diag
	output, wait, err := startTool(ctx, cmd)
	if err != nil {
		return err
	}
	defer output.Close()
	var result string
	var sourceMP4 bool
	files := 0
	haveCover := false
	failure, readErr := ytdlp.ReadProgress(output, func(p ytdlp.Progress) {
		if p.File != "" {
			files++
			result, sourceMP4 = p.File, p.SourceMP4
			p.File, p.Title = "", ""
		}
		if filepath.IsLocal(p.CoverPath) {
			p.CoverPath = filepath.Join(dir, p.CoverPath)
		}
		if p.CoverPath != "" && validate.OutputPath(dir, p.CoverPath) {
			p.Cover = decodeCover(p.CoverPath)
			haveCover = p.Cover != nil
		}
		if !haveCover && (p.CoverPath != "" || files != 0 || p.Meta != (ytdlp.Metadata{})) {
			p.Cover = loadCover(dir)
			haveCover = p.Cover != nil
		}
		report(p)
	})
	if readErr != nil {
		output.Close()
	}
	err = wait()
	if msg := diag.Message(); msg != "" {
		failure = msg
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case readErr != nil:
		return readErr
	case err != nil && failure != "":
		if d.Media == "Video" && d.Codec == "Efficiency" && strings.Contains(failure, "Requested format is not available") {
			return errEfficiency
		}
		return downloadFailure(failure)
	case err != nil:
		return downloadFailure("yt-dlp: " + err.Error())
	case files != 1:
		return errors.New("Expected one completed download.")
	}
	if d.Media == "Video" {
		result, err = d.finishVideo(ctx, bin, dir, result, sourceMP4)
	} else {
		result, err = d.finishAudio(ctx, bin, dir, result)
	}
	if err != nil {
		return err
	}
	saved, err := publishMedia(dir, d.Folder, result)
	if err == nil {
		report(saved)
	}
	return err
}

func startTool(ctx context.Context, cmd *exec.Cmd) (io.ReadCloser, func() error, error) {
	output, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	wait, err := tools.Start(ctx, cmd)
	if err != nil {
		output.Close()
		cmd.Stdout.(*os.File).Close()
		return nil, nil, fmt.Errorf("Download sandbox: %w", err)
	}
	return output, wait, nil
}
