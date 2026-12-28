package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/karyeet/ytdlp-gui/internal/tools"
	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func TestPresetVideoFiles(t *testing.T) {
	work := t.TempDir()
	file := filepath.Join(work, "video & one.mp4")
	if err := os.WriteFile(file, []byte("clip"), 0600); err != nil {
		t.Fatal(err)
	}
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	for _, tc := range []struct{ mode, video, audio, want string }{
		{"", "vp9", "aac", ".mkv"},
		{"", "h264", "aac", ".mp4"},
		{"Automatic", "vp9", "aac", ".mkv"},
		{"Automatic", "h264", "aac", ".mp4"},
		{"Compatibility", "h264", "aac", ".mp4"},
		{"Compatibility", "h264", "opus", ".mkv"},
		{"Compatibility", "h264", "", ".mp4"},
		{"Compatibility", "vp9", "aac", ".mkv"},
		{"Compatibility", "hevc", "aac", ".mp4"},
		{"Compatibility", "hevc", "opus", ".mkv"},
		{"Compatibility", "av1", "aac", ".mp4"},
		{"Compatibility", "mpeg4", "mp3", ".mkv"},
		{"Compatibility", "", "aac", ""},
		{"Efficiency", "av1", "aac", ".mp4"},
		{"Efficiency", "av1", "opus", ".mkv"},
		{"Efficiency", "vp9", "aac", ".mkv"},
		{"Efficiency", "h264", "aac", ".mp4"},
		{"Efficiency", "hevc", "aac", ".mp4"},
		{"Highest bitrate", "hevc", "aac", ".mp4"},
		{"Highest bitrate", "vp9", "aac", ".mkv"},
		{"Highest bitrate", "av1", "aac", ".mp4"},
		{"Highest bitrate", "h264", "opus", ".mkv"},
		{"Highest bitrate", "mpeg4", "mp3", ".mkv"},
		{"Highest bitrate", "", "aac", ""},
	} {
		t.Run(tc.mode+"/"+tc.video+"/"+tc.audio, func(t *testing.T) {
			remuxed := false
			mediaTool = func(_ context.Context, bin, dir, name string, args ...string) ([]byte, error) {
				if bin != "bin" || dir != work || (!slices.Contains(args, file) && args[len(args)-1] != strings.TrimSuffix(file, ".mp4")+".mkv") {
					t.Fatal(bin, dir, args)
				}
				if name == "ffprobe" {
					if filepath.Ext(args[len(args)-1]) == ".mkv" {
						return []byte(strings.Replace(string(probeFixture(tc.video, tc.audio)), "mov,mp4,m4a,3gp,3g2,mj2", "matroska,webm", 1)), nil
					}
					return probeFixture(tc.video, tc.audio), nil
				}
				if name != "ffmpeg" || !slices.Contains(args, "copy") || slices.Contains(args, "-c:a") || slices.Contains(args, "-c:v") || !slices.Contains(args, "-n") || args[len(args)-1] != strings.TrimSuffix(file, ".mp4")+".mkv" {
					t.Fatal(name, args)
				}
				remuxed = true
				return nil, os.WriteFile(args[len(args)-1], []byte("output"), 0600)
			}
			d := download{Media: "Video", Codec: tc.mode, Format: "Auto"}
			if tc.mode == "" {
				d.Format = "MKV"
			}
			got, err := d.finishVideo(t.Context(), "bin", work, file, true)
			if (err != nil) != (tc.want == "") || filepath.Ext(got) != tc.want || remuxed != (tc.want == ".mkv") {
				t.Fatalf("got %q, remux %v, err %v", got, remuxed, err)
			}
		})
	}
}

func probeFixture(v, a string) []byte {
	var streams []string
	if v != "" {
		streams = append(streams, fmt.Sprintf(`{"codec_type":"video","codec_name":%q}`, v))
	}
	if a != "" {
		streams = append(streams, fmt.Sprintf(`{"codec_type":"audio","codec_name":%q}`, a))
	}
	return []byte(`{"format":{"format_name":"mov,mp4,m4a,3gp,3g2,mj2"},"streams":[` + strings.Join(streams, ",") + `]}`)
}

func TestPresetFailures(t *testing.T) {
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	work := t.TempDir()
	d := download{Media: "Video", Codec: "Efficiency", Format: "Auto"}
	file := filepath.Join(work, "video.mp4")
	mkv := filepath.Join(work, "video.mkv")
	for _, path := range []string{file, mkv} {
		if err := os.WriteFile(path, []byte("clip"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{filepath.Join(work, "missing.mp4"), filepath.Join(t.TempDir(), "bad.mp4"), filepath.Join(work, "bad.exe")} {
		if _, err := d.finishVideo(t.Context(), "bin", work, path, true); err == nil {
			t.Fatal("accepted", path)
		}
	}
	for _, data := range [][]byte{nil, []byte("invalid"), []byte(`{"format":{"format_name":"matroska,webm"},"streams":[{"codec_type":"video","codec_name":"vp9"}]}`), probeFixture("vp9", "aac")} {
		mediaTool = func(_ context.Context, _, _, name string, args ...string) ([]byte, error) {
			if name == "ffmpeg" || data == nil {
				return nil, os.ErrPermission
			}
			return data, nil
		}
		if _, err := d.finishVideo(t.Context(), "bin", work, file, true); err == nil {
			t.Fatal("accepted failed probe or remux", string(data))
		}
	}
	mediaTool = func(_ context.Context, _, _, name string, args ...string) ([]byte, error) {
		if name != "ffprobe" {
			t.Fatal("unexpected second remux")
		}
		return []byte(`{"format":{"format_name":"matroska,webm"},"streams":[{"codec_type":"video","codec_name":"vp9"},{"codec_type":"subtitle","codec_name":"subrip"}]}`), nil
	}
	if got, err := d.finishVideo(t.Context(), "bin", work, mkv, false); err != nil || got != mkv {
		t.Fatal(got, err)
	}
}

func TestOriginalMatroskaStaysMatroska(t *testing.T) {
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	dir := t.TempDir()
	file := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(file, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ profile, format, video, audio string }{
		{"", "MP4", "h264", "aac"},
		{"Automatic", "MP4", "h264", "aac"},
		{"Automatic", "MKV", "h264", "aac"},
		{"Compatibility", "Auto", "h264", "aac"},
		{"Compatibility", "MP4", "h264", "opus"},
		{"Highest bitrate", "Auto", "hevc", "aac"},
		{"Efficiency", "Auto", "av1", "aac"},
	} {
		t.Run(tc.profile+"/"+tc.format, func(t *testing.T) {
			mediaTool = func(_ context.Context, _, _, name string, args ...string) ([]byte, error) {
				if name != "ffprobe" || args[len(args)-1] != file {
					t.Fatalf("unexpected conversion: %s %v", name, args)
				}
				return testStreams("matroska,webm", "video/"+tc.video, "audio/"+tc.audio), nil
			}
			d := download{Media: "Video", Codec: tc.profile, Format: tc.format}
			if got, err := d.finishVideo(t.Context(), "bin", dir, file, false); err != nil || got != file {
				t.Fatal(got, err)
			}
		})
	}
}

func TestPresetRunner(t *testing.T) {
	path := stubDownloader(t, "save")
	bin := filepath.Dir(path)
	// A signed yt-dlp update can live in a different folder. Only the
	// verified bundle directory may supply FFmpeg and ffprobe.
	stubPath := filepath.Join(t.TempDir(), "yt-dlp")
	if tools.ExecutableSuffix == "" {
		if err := os.Link(path, stubPath); err != nil {
			t.Fatal(err)
		}
	}
	oldPrepare := prepareTools
	prepareTools = func(ctx context.Context, folder string) (tools.Paths, error) {
		paths, err := oldPrepare(ctx, folder)
		if tools.ExecutableSuffix == "" {
			paths.YTDLP = stubPath
		}
		return paths, err
	}
	if _, err := mediaTool(t.Context(), bin, t.TempDir(), "ffprobe", "-version"); err == nil {
		t.Fatal("invalid probe executed")
	}
	d := download{Link: "https://example.org/watch", Folder: t.TempDir(), Media: "Video", Format: "Auto", Codec: "Highest bitrate", Quality: "Best"}
	if err := d.run(t.Context(), func(ytdlp.Progress) {}); err == nil {
		t.Fatal("saved video despite failed probe")
	}
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	mediaTool = func(_ context.Context, actual, _, _ string, _ ...string) ([]byte, error) {
		if tools.ExecutableSuffix == "" && actual != bin {
			t.Errorf("media tool directory %q, want %q", actual, bin)
		}
		return probeFixture("h264", "aac"), nil
	}
	if err := d.run(t.Context(), func(ytdlp.Progress) {}); err != nil {
		t.Fatal(err)
	}
	stubTool(t, "unavailable")
	for _, mode := range []string{"Compatibility", "Efficiency", "Highest bitrate"} {
		d.Codec = mode
		d.Format = "MP4"
		err := d.run(t.Context(), func(ytdlp.Progress) {})
		var failure downloadFailure
		if err == nil || !errors.As(err, &failure) {
			t.Fatal(mode, err)
		}
	}
}

func TestMediaToolSandbox(t *testing.T) {
	bin := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"+tools.ExecutableSuffix), data, 0755); err != nil {
		t.Fatal(err)
	}
	data, err = mediaTool(t.Context(), bin, t.TempDir(), "ffprobe", "probe-fixture")
	if err != nil || string(data) != string(probeFixture("vp9", "opus")) {
		t.Fatalf("sandboxed probe output %q, error %v", data, err)
	}
}

func TestTemporaryMKVFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(path, []byte("verified MKV"), 0600); err != nil {
		t.Fatal(err)
	}
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	d := download{Media: "Video", Codec: "Automatic", Format: "MP4", Subtitles: "en"}
	for _, tc := range []string{"failed", "missing audio", "cancelled"} {
		t.Run(tc, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			attempted := false
			mediaTool = func(_ context.Context, _, _, tool string, args ...string) ([]byte, error) {
				file := args[len(args)-1]
				if tool == "ffmpeg" {
					attempted = true
					if tc == "cancelled" {
						cancel()
						return nil, ctx.Err()
					}
					if tc == "failed" {
						return nil, os.ErrPermission
					}
					return nil, os.WriteFile(file, []byte("output"), 0600)
				}
				if file == path {
					return testStreams("matroska", "video/h264", "audio/aac", "subtitle/subrip"), nil
				}
				return testStreams("mp4", "video/h264", "subtitle/mov_text"), nil
			}
			got, err := d.finishVideo(ctx, "bin", dir, path, true)
			if !attempted {
				t.Fatal("expected a conversion attempt")
			}
			if tc == "cancelled" {
				if !errors.Is(err, context.Canceled) || got != "" {
					t.Fatal(got, err)
				}
			} else if err != nil || got != path {
				t.Fatal("lost compatible MKV", got, err)
			}
		})
	}
}

func TestSingleFilesKeepTheirContainer(t *testing.T) {
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	for _, tc := range []struct{ ext, format, video, audio string }{
		{"mp4", "mov,mp4", "vp9", "opus"}, {"webm", "matroska,webm", "vp9", "opus"}, {"mkv", "matroska,webm", "h264", "aac"},
		{"flv", "flv", "flv1", "mp3"}, {"mov", "mov,mp4", "prores", "pcm_s16le"}, {"ts", "mpegts", "mpeg2video", "mp2"},
		{"3gp", "mov,mp4,m4a,3gp", "h263", "amr_nb"}, {"avi", "avi", "msmpeg4v3", "mp3"}, {"mpeg", "mpeg", "mpeg1video", "mp2"},
		{"mpg", "mpeg", "mpeg2video", "mp2"}, {"m4v", "mov,mp4", "h264", "aac"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "original."+tc.ext)
			if err := os.WriteFile(path, []byte("source"), 0600); err != nil {
				t.Fatal(err)
			}
			mediaTool = func(_ context.Context, _, _, name string, args ...string) ([]byte, error) {
				if name != "ffprobe" || args[len(args)-1] != path {
					t.Fatal("rewrote original", name, args)
				}
				return testStreams(tc.format, "video/"+tc.video, "audio/"+tc.audio), nil
			}
			for _, mode := range ytdlp.CodecFormats {
				d := download{Media: "Video", Codec: mode, Format: "Auto"}
				if got, err := d.finishVideo(t.Context(), "bin", dir, path, false); err != nil || got != path {
					t.Fatal(mode, got, err)
				}
			}
		})
	}
}

func TestSingleFileSafety(t *testing.T) {
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	dir := t.TempDir()
	path := filepath.Join(dir, "file.webm")
	if err := os.WriteFile(path, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	d := download{Media: "Video", Codec: "Automatic"}
	for _, data := range [][]byte{testStreams("mp4", "video/vp9"), testStreams("matroska"), testStreams("matroska", "audio/opus"), testStreams("matroska", "video/")} {
		mediaTool = func(context.Context, string, string, string, ...string) ([]byte, error) { return data, nil }
		if got, err := d.finishVideo(t.Context(), "bin", dir, path, false); err == nil || got != "" {
			t.Fatalf("invalid native video accepted: %s", data)
		}
	}
}
