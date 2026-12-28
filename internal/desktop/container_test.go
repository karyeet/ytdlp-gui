package desktop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func testStreams(format string, tracks ...string) []byte {
	var streams []map[string]string
	for _, track := range tracks {
		kind, codec, _ := strings.Cut(track, "/")
		streams = append(streams, map[string]string{"codec_type": kind, "codec_name": codec})
	}
	b, _ := json.Marshal(map[string]any{"format": map[string]string{"format_name": format}, "streams": streams})
	return b
}

func TestRejectBadRemux(t *testing.T) {
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	for _, tc := range []struct {
		name   string
		result []byte
	}{
		{"missing", nil},
		{"unreadable", []byte("bad json")},
		{"wrong container", testStreams("mp4", "video/vp9", "audio/opus", "subtitle/subrip")},
		{"missing audio", testStreams("matroska", "video/vp9", "subtitle/subrip")},
		{"changed video", testStreams("matroska", "video/av1", "audio/opus", "subtitle/subrip")},
		{"changed audio", testStreams("matroska", "video/vp9", "audio/aac", "subtitle/subrip")},
		{"lost subtitles", testStreams("matroska", "video/vp9", "audio/opus")},
		{"wrong subtitle codec", testStreams("matroska", "video/vp9", "audio/opus", "subtitle/mov_text")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubDownloader(t, "save")
			mediaTool = func(_ context.Context, _, _, tool string, args ...string) ([]byte, error) {
				path := args[len(args)-1]
				if tool == "ffmpeg" {
					if tc.result != nil {
						return nil, os.WriteFile(path, []byte("output"), 0600)
					}
					return nil, nil
				}
				if filepath.Ext(path) == ".mkv" {
					return tc.result, nil
				}
				return testStreams("mp4", "video/vp9", "audio/opus", "subtitle/mov_text"), nil
			}
			d := download{Media: "Video", Codec: "Automatic", Format: "MP4", Quality: "Best", Link: "https://example.org/test", Folder: t.TempDir()}
			if err := d.run(t.Context(), func(ytdlp.Progress) {}); err == nil {
				t.Error("accepted unverified remux")
			}
			if files, err := os.ReadDir(d.Folder); err != nil || len(files) > 0 {
				t.Error("published unverified output", files, err)
			}
		})
	}
}

func TestVideoTrackPolicy(t *testing.T) {
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	for _, tc := range []struct {
		name, source, want string
		tracks             []string
	}{
		{"second video", "mp4", "mkv", []string{"video/h264", "video/vp9", "audio/aac"}},
		{"second audio", "mp4", "mkv", []string{"video/h264", "audio/aac", "audio/opus"}},
		{"unknown video", "mkv", "", []string{"video/unknown", "audio/aac"}},
		{"missing codec", "mp4", "", []string{"video/h264", "audio/"}},
		{"unsupported audio", "mkv", "", []string{"video/av1", "audio/ac4"}},
		{"unknown subtitle", "mp4", "", []string{"video/h264", "subtitle/unknown"}},
		{"unknown stream", "mkv", "", []string{"video/av1", "unknown/unknown"}},
		{"styled subtitles", "mkv", "mkv", []string{"video/h264", "audio/aac", "subtitle/ass"}},
		{"bitmap subtitles", "mkv", "mkv", []string{"video/hevc", "audio/aac", "subtitle/hdmv_pgs_subtitle"}},
		{"movie text", "mp4", "mp4", []string{"video/h264", "audio/aac", "subtitle/mov_text"}},
		{"matroska text in mp4", "mp4", "mkv", []string{"video/av1", "subtitle/subrip"}},
		{"wrong text in mkv", "mkv", "", []string{"video/vp9", "subtitle/mov_text"}},
		{"metadata", "mp4", "mp4", []string{"video/av1", "audio/aac", "data/bin_data"}},
		{"empty", "mp4", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			input := filepath.Join(work, "movie."+tc.source)
			if err := os.WriteFile(input, []byte("input"), 0600); err != nil {
				t.Fatal(err)
			}
			mediaTool = func(_ context.Context, _, _, name string, args ...string) ([]byte, error) {
				path := args[len(args)-1]
				if name == "ffmpeg" {
					if !slices.Contains(args, "copy") {
						t.Error("re-encoded media")
					}
					return nil, os.WriteFile(path, []byte("output"), 0600)
				}
				format := "mp4"
				if filepath.Ext(path) == ".mkv" {
					format = "matroska"
				}
				return testStreams(format, tc.tracks...), nil
			}
			d := download{Media: "Video", Format: "MP4", Codec: "Automatic"}
			got, err := d.finishVideo(t.Context(), "bin", work, input, tc.source == "mp4")
			if (err != nil) != (tc.want == "") || strings.TrimPrefix(filepath.Ext(got), ".") != tc.want {
				t.Errorf("wanted %q, got %q (%v)", tc.want, got, err)
			}
		})
	}
}

func TestRejectIncorrectAudioDownload(t *testing.T) {
	stubTool(t, "save")
	for _, format := range []string{"Auto", "Original", "MP3", "M4A"} {
		d := download{Media: "Audio", Format: format, Folder: t.TempDir(), Quality: "Best", Link: "https://example.org/test"}
		if err := d.run(t.Context(), func(ytdlp.Progress) {}); err == nil {
			t.Errorf("%s accepted a video as an audio download", format)
		}
	}
}

func TestAudioContainers(t *testing.T) {
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	for _, tc := range []struct{ request, ext, format, codec, want string }{
		{"Auto", "mp3", "mp3", "mp3", "mp3"},
		{"Auto", "m4a", "mp4,m4a", "aac", ""},
		{"MP3", "mp3", "mp3", "mp3", "mp3"},
		{"M4A", "m4a", "mov,mp4,m4a", "aac", "m4a"},
		{"M4A", "mp3", "mp3", "mp3", ""},
		{"M4A", "m4a", "mp4,m4a", "opus", ""},
		{"MP3", "mp3", "mp3", "aac", ""},
		{"Original", "m4a", "mp4,m4a", "alac", "m4a"},
		{"Original", "m4a", "mp4,m4a", "opus", "mka"},
		{"Original", "mp4", "mp4,m4a", "opus", "mka"},
		{"Original", "webm", "matroska,webm", "opus", "webm"},
		{"Original", "weba", "matroska,webm", "vorbis", "weba"},
		{"Original", "webm", "matroska,webm", "aac", "mka"},
		{"Original", "mka", "matroska,webm", "ac3", "mka"},
		{"Original", "ogg", "ogg", "vorbis", "ogg"},
		{"Original", "opus", "ogg", "opus", "opus"},
		{"Original", "aac", "aac", "aac", "aac"},
		{"Original", "flac", "flac", "flac", "flac"},
		{"Original", "wav", "wav", "pcm_s16le", "wav"},
		{"Original", "mp3", "ogg", "opus", ""},
		{"Original", "wav", "wav", "unknown", ""},
		{"Original", "mp4", "mp4", "unknown", ""},
		{"Original", "exe", "mp4", "aac", ""},
	} {
		t.Run(tc.request+"/"+tc.ext+"/"+tc.codec, func(t *testing.T) {
			work := t.TempDir()
			input := filepath.Join(work, "clip."+tc.ext)
			if err := os.WriteFile(input, []byte("clip"), 0600); err != nil {
				t.Fatal(err)
			}
			mediaTool = func(_ context.Context, _, _, name string, args ...string) ([]byte, error) {
				path := args[len(args)-1]
				if name == "ffmpeg" {
					if !slices.Contains(args, "copy") || slices.Contains(args, "-c:a") {
						t.Fatal("changed original audio")
					}
					if !strings.Contains(strings.Join(args, " "), "-f matroska") {
						t.Fatal("MKA requires an explicit muxer", args)
					}
					return nil, os.WriteFile(path, []byte("output"), 0600)
				}
				format := tc.format
				if path != input {
					format = "matroska,webm"
				}
				return testStreams(format, "audio/"+tc.codec), nil
			}
			d := download{Media: "Audio", Format: tc.request, Codec: "Compatibility"}
			got, err := d.finishAudio(t.Context(), "bin", work, input)
			if (err != nil) != (tc.want == "") || strings.TrimPrefix(filepath.Ext(got), ".") != tc.want {
				t.Errorf("wanted %q, got %q (%v)", tc.want, got, err)
			}
		})
	}
}

func TestRejectBadAudioRemux(t *testing.T) {
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	work := t.TempDir()
	path := filepath.Join(work, "clip.m4a")
	if err := os.WriteFile(path, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	mediaTool = func(_ context.Context, _, _, name string, args ...string) ([]byte, error) {
		file := args[len(args)-1]
		if name == "ffmpeg" {
			return nil, os.WriteFile(file, []byte("changed"), 0600)
		}
		if path == file {
			return testStreams("mp4", "audio/opus"), nil
		}
		return testStreams("matroska", "audio/aac"), nil
	}
	d := download{Media: "Audio", Format: "Original"}
	if _, err := d.finishAudio(t.Context(), "bin", work, path); err == nil {
		t.Fatal("accepted different audio")
	}
}

func TestAudioCoverArt(t *testing.T) {
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	work := t.TempDir()
	file := filepath.Join(work, "song.mp3")
	if err := os.WriteFile(file, []byte("music"), 0600); err != nil {
		t.Fatal(err)
	}
	mediaTool = func(_ context.Context, _, _, name string, args ...string) ([]byte, error) {
		if name != "ffprobe" || !strings.Contains(strings.Join(args, " "), "attached_pic") {
			t.Fatal(name, args)
		}
		return []byte(`{"format":{"format_name":"mp3"},"streams":[{"codec_type":"audio","codec_name":"mp3"},{"codec_type":"video","codec_name":"mjpeg","disposition":{"attached_pic":1}}]}`), nil
	}
	d := download{Media: "Audio", Format: "MP3"}
	if got, err := d.finishAudio(t.Context(), "bin", work, file); err != nil || got != file {
		t.Fatal(got, err)
	}
}

func TestRemuxSubtitleTracks(t *testing.T) {
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	for _, tc := range []struct {
		source, target string
		before, after  []string
		flags          []string
	}{
		{"mkv", "mp4", []string{"video/h264", "audio/aac", "subtitle/subrip", "subtitle/subrip"}, []string{"video/h264", "audio/aac", "subtitle/mov_text", "subtitle/mov_text"}, []string{"-c:s:0", "mov_text", "-c:s:1", "mov_text"}},
		{"mp4", "mkv", []string{"video/vp9", "audio/aac", "subtitle/ass", "subtitle/mov_text"}, []string{"video/vp9", "audio/aac", "subtitle/ass", "subtitle/subrip"}, []string{"-c:s:1", "subrip"}},
	} {
		t.Run(tc.target, func(t *testing.T) {
			work := t.TempDir()
			input := filepath.Join(work, "movie."+tc.source)
			if err := os.WriteFile(input, []byte("input"), 0600); err != nil {
				t.Fatal(err)
			}
			mediaTool = func(_ context.Context, _, _, name string, args ...string) ([]byte, error) {
				path := args[len(args)-1]
				if name == "ffmpeg" {
					i := slices.Index(args, "copy")
					if i < 0 || !slices.Equal(args[i+1:len(args)-1], tc.flags) {
						t.Fatal(args)
					}
					return nil, os.WriteFile(path, []byte("result"), 0600)
				}
				format := "mp4"
				if filepath.Ext(path) == ".mkv" {
					format = "matroska"
				}
				if path == input {
					return testStreams(format, tc.before...), nil
				}
				return testStreams(format, tc.after...), nil
			}
			d := download{Format: "MP4", Codec: "Automatic"}
			if got, err := d.finishVideo(t.Context(), "bin", work, input, true); err != nil || filepath.Ext(got) != "."+tc.target {
				t.Fatal(got, err)
			}
		})
	}
}
