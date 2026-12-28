//go:build integration

package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/karyeet/ytdlp-gui/internal/localfs"
	"github.com/karyeet/ytdlp-gui/internal/tools"
	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

// Test the shipped starter in isolation. A real user's signed update cache
// must not influence the result or be created by these tests.
func usePackagedTools(t *testing.T) {
	t.Helper()
	cache := t.TempDir()
	t.Setenv("HOME", cache)
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("XDG_CACHE_HOME", cache)
	previous, old, prepare := bundleDir, packagedHashes, prepareTools
	t.Cleanup(func() { bundleDir, packagedHashes, prepareTools = previous, old, prepare })
	bundleDir = filepath.Join(os.Getenv("BUNDLE"), "tools")
	packagedHashes = os.Getenv("BUNDLE_HASHES")
	prepareTools = func(_ context.Context, folder string) (tools.Paths, error) {
		return tools.VerifyBundle(bundleDir, folder, packagedHashes)
	}
}

// Exercise the package with no network beyond the loopback media fixture.
func TestLocalDownload(t *testing.T) {
	usePackagedTools(t)
	var resumed atomic.Bool
	payload := paddedMP4(64 << 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/watch":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<html><head><title>Local test</title><meta property="og:image" content="http://%s/cover.png"></head><body><video poster="/cover.png"><source src="/sample.mp4" type="video/mp4" label="360p" data-res="360"></video></body></html>`, r.Host)
			return
		case "/cover.png":
			w.Header().Set("Content-Type", "image/png")
			png.Encode(w, sampleCover(1))
			return
		case "/sample.mp4":
			if r.Header.Get("Range") == "bytes=16384-" {
				resumed.Store(true)
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "sample.mp4", time.Time{}, bytes.NewReader(payload))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	d := download{Link: server.URL + "/watch", Folder: t.TempDir(), Media: "Video", Quality: "Best", Format: "MP4"}
	if runtime.GOOS == "windows" {
		embeddedFixture(t, payload, "video/mp4", "mp4")
	}
	var gotTitle, gotProgress, gotCover, gotHeight bool
	var file string
	err := d.run(ctx, func(p ytdlp.Progress) {
		gotCover = gotCover || p.Cover != nil
		gotHeight = gotHeight || p.Meta.Height == 360
		if p.Status != "" && !gotCover {
			t.Error("missing thumbnail during download")
		}

		gotTitle = gotTitle || p.Title != "" && p.File == ""
		gotProgress = gotProgress || strings.Contains(p.Status, "%")
		if p.File != "" {
			file = p.File
		}
	})
	if err != nil {
		t.Fatal("local fixture download failed", err)
	}
	if !gotHeight || !gotCover || !gotTitle || !gotProgress || filepath.Dir(file) != d.Folder {
		t.Fatal("missing download metadata")
	}
	data, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(data, payload) {
		t.Fatalf("downloaded bytes differ: %v", err)
	}
	// Download the same media again with the packaged tools. Exercise HTTP
	// resume on Linux and the embedded fixture in the Windows sandbox.
	copyJob := item{download: d, state: completed}
	work := ""
	if runtime.GOOS == "linux" {
		work = filepath.Join(t.TempDir(), "job")
		if err := localfs.PrepareWork(work); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, filepath.Base(file)+".part"), payload[:16384], 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.runWithWork(ctx, work, copyJob.update); err != nil {
		t.Fatal(err)
	}
	numbered := strings.TrimSuffix(file, ".mp4") + "-1.mp4"
	if copyJob.file != numbered || (work != "" && !resumed.Load()) {
		t.Fatal("missing HTTP range resume or incorrect file", copyJob.file)
	}
	checkFile(t, numbered, string(payload))
	if err := copyJob.deleteFile(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(numbered); !os.IsNotExist(err) {
		t.Fatal("numbered download still present", err)
	}
	checkFile(t, file, string(payload))
}

func silentWAV(t *testing.T) []byte {
	t.Helper()
	// One second of silent mono PCM, no external media or network required.
	var data bytes.Buffer
	data.WriteString("RIFF")
	put := func(v any) {
		if err := binary.Write(&data, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	put(uint32(36 + 88200))
	data.WriteString("WAVEfmt ")
	put(uint32(16))
	put(uint16(1))
	put(uint16(1))
	put(uint32(44100))
	put(uint32(88200))
	put(uint16(2))
	put(uint16(16))
	data.WriteString("data")
	put(uint32(88200))
	data.Write(make([]byte, 88200))
	return data.Bytes()
}

func TestSandboxAudio(t *testing.T) {
	usePackagedTools(t)
	embeddedFixture(t, silentWAV(t), "audio/wav", "wav")
	for _, tc := range []struct{ profile, format, ext, codec string }{
		{"Automatic", "Auto", ".wav", "pcm_s16le"},
		{"Compatibility", "Auto", ".mp3", "mp3"},
		{"Efficiency", "Auto", ".wav", "pcm_s16le"},
		{"Highest bitrate", "Auto", ".wav", "pcm_s16le"},
		{"Efficiency", "MP3", ".mp3", "mp3"},
		{"Efficiency", "M4A", ".m4a", "aac"},
		{"Compatibility", "Original", ".wav", "pcm_s16le"},
	} {
		t.Run(tc.profile+"/"+tc.format, func(t *testing.T) {
			w, finish := downloadWindow(t)
			w.media.SetSelected("Audio")
			w.codec.SetSelected(tc.profile)
			if tc.format == "Auto" {
				submitLink(t, w)
			} else {
				// Older queue entries retain their explicitly requested output.
				w.jobs = queue{{id: newID(), state: waiting, download: download{Media: "Audio", Folder: w.folder, Quality: "Best", Link: "https://example.invalid/old", Format: tc.format, Codec: tc.profile}}}
				w.saveQueue()
				restored, _, err := w.store.load()
				if err != nil || len(restored) != 1 {
					t.Fatal("failed to restore manual audio job", err)
				}
				w.jobs = restored
				w.startNext()
			}
			finish()
			j := w.jobs[0]
			out, err := os.ReadFile(j.file)
			if err != nil || filepath.Ext(j.file) != tc.ext || len(out) < 128 ||
				(tc.ext == ".mp3" && (len(out) < 1000 || !bytes.HasPrefix(out, []byte("ID3")))) ||
				(tc.ext == ".wav" && !bytes.Equal(out, silentWAV(t))) {
				t.Fatal("invalid audio output", err, len(out))
			}
			probe := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffprobe"+tools.ExecutableSuffix), "-v", "error", "-select_streams", "a", "-show_entries", "stream=codec_name", "-of", "csv=p=0", j.file)
			if data, err := probe.CombinedOutput(); err != nil || strings.TrimSpace(string(data)) != tc.codec {
				t.Fatalf("expected %s audio: %s, %v", tc.codec, data, err)
			}
		})
	}
}

// Windows AppContainer deliberately blocks loopback. Feed the real downloader
// an in-memory media URL via a private info file, without a firewall exemption
// or enabling file:// in the app. Unix also exercises this path in CI.
func embeddedFixture(t *testing.T, data []byte, kind, ext string) {
	t.Helper()
	var cover bytes.Buffer
	if err := png.Encode(&cover, sampleCover(1)); err != nil {
		t.Fatal(err)
	}
	fixture := map[string]any{
		"extractor": "generic", "extractor_key": "Generic", "id": "fixture", "title": "Local test", "height": 360, "ext": ext,
		"url":       "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data),
		"thumbnail": "data:image/png;base64," + base64.StdEncoding.EncodeToString(cover.Bytes()),
	}
	if kind == "video/x-matroska" {
		track := func(ext, text string) []map[string]string { return []map[string]string{{"ext": ext, "data": text}} }
		vtt := track("vtt", "WEBVTT\n\n00:00:00.000 --> 00:00:00.750\nHello\n\n")
		fixture["subtitles"] = map[string]any{"en": vtt, "es": track("srt", "1\n00:00:00,000 --> 00:00:00,750\nHola\n\n"), "live_chat": vtt}
		fixture["automatic_captions"] = map[string]any{"de": vtt}
	}
	if kind == "audio/wav" {
		fixture["vcodec"] = "none"
		fixture["acodec"] = "pcm_s16le"
	}
	loadFixture(t, fixture)
}

func loadFixture(t *testing.T, fixture map[string]any) {
	t.Helper()
	raw, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	old := downloaderCommand
	t.Cleanup(func() { downloaderCommand = old })
	downloaderCommand = func(ctx context.Context, work, path string, args ...string) *exec.Cmd {
		input := filepath.Join(work, "fixture.info.json")
		if err := os.WriteFile(input, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return old(ctx, work, path, append(args[:len(args)-2], "--load-info-json", input)...)
	}
}

// Exercise remuxing and embedding in the sandbox. Probe the published file,
// not just the command line or temporary subtitle files.
func TestEmbeddedSubtitles(t *testing.T) {
	usePackagedTools(t)
	input := filepath.Join(t.TempDir(), "sample.mkv")
	cmd := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffmpeg"+tools.ExecutableSuffix), "-v", "error", "-i", "pipe:0", "-c:a", "aac", input)
	cmd.Stdin = bytes.NewReader(silentWAV(t))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	data, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	embeddedFixture(t, data, "video/x-matroska", "mkv")
	for _, tc := range []struct {
		subs string
		want []string
	}{
		{"en", []string{"eng"}},
		{"en, es", []string{"eng", "spa"}},
		{"es", []string{"spa"}},
		{"de", nil},
		{"", nil},
	} {
		t.Run(tc.subs, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			w, finish := downloadWindow(t)
			selectLanguages(t, w, tc.subs)
			submitLink(t, w)
			finish()
			j := w.jobs[0]
			entries, err := os.ReadDir(w.folder)
			if err != nil || len(entries) != 1 || filepath.Ext(j.file) != ".mkv" {
				t.Fatal("unexpected output", entries, j.file, err)
			}
			probe := exec.CommandContext(ctx, filepath.Join(bundleDir, "ffprobe"+tools.ExecutableSuffix), "-v", "error", "-select_streams", "s", "-show_entries", "stream_tags=language", "-of", "csv=p=0", j.file)
			out, err := probe.CombinedOutput()
			got := strings.Fields(string(out))
			slices.Sort(got)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("subtitle languages %q, want %v: %v", out, tc.want, err)
			}
		})
	}
}

// Let the packaged yt-dlp choose between distinguishable local streams.
// The payload identifies what reached the final file, independent of CLI syntax.
func TestDesktopCodecFormats(t *testing.T) {
	usePackagedTools(t)
	stream := func(id, video, audio string, height, rate int) map[string]any {
		return map[string]any{
			"format_id": id, "vcodec": video, "acodec": audio, "height": height, "tbr": rate, "ext": "mp4",
			"url": "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(codecSample(id, video, audio)),
		}
	}
	// A site may give its AVC stream a higher quality rank than VP9.
	// Efficiency should still prefer VP9 at the same resolution.
	rankedAVC := stream("ranked", "avc1", "mp4a", 1080, 3400)
	rankedAVC["quality"] = 5
	ranked := []map[string]any{rankedAVC, stream("vp9", "vp9", "opus", 1080, 2200)}
	audioChoices := []map[string]any{
		stream("aac", "avc1", "mp4a.40.2", 1080, 2300),
		stream("opus", "avc1", "opus", 1080, 2300),
	}
	choices := []map[string]any{
		stream("avc", "avc1.640028", "mp4a.40.2", 1080, 3000),
		stream("hevc", "hev1", "mp4a.40.2", 1080, 6000),
		stream("vp9", "vp9", "opus", 1080, 2200),
		stream("av1", "av01", "mp4a", 1080, 1500),
		stream("low", "avc1", "mp4a.40.2", 720, 7000),
	}
	for _, tc := range []struct {
		mode, quality, want string
		formats             []map[string]any
	}{
		{"Automatic", "Best", "av1", choices},
		{"Automatic", "Best", "vp9", choices[2:3]},
		{"Automatic", "Best", "vp9", []map[string]any{stream("vp9", "vp09.00.41.08", "mp4a", 720, 2500)}},
		{"Automatic", "Best", "vp9", []map[string]any{
			stream("vp9", "vp09.00.41.08", "none", 720, 2500),
			stream("aac", "none", "mp4a.40.2", 0, 128),
		}},
		{"Highest bitrate", "Best", "low", choices},
		{"Highest bitrate", "Best", "hevc", choices[:4]},
		{"Highest bitrate", "1080p", "low", append(choices, stream("big", "vp9", "opus", 2160, 9000))},
		{"Compatibility", "Best", "avc", choices},
		{"Compatibility", "Best", "aac", audioChoices},
		{"Compatibility", "Best", "opus", []map[string]any{audioChoices[1], choices[1], choices[2]}},
		// VP9 wins even when HEVC comes with AAC and a higher bitrate.
		{"Compatibility", "Best", "vp9", choices[1:4]},
		{"Compatibility", "Best", "vp9", []map[string]any{
			choices[1],
			stream("vp9", "vp09.00.41.08", "none", 720, 2200),
			stream("opus-audio", "none", "opus", 0, 140),
		}},
		{"Compatibility", "Best", "hevc", []map[string]any{choices[1], choices[3]}},
		{"Compatibility", "Best", "hevc-opus", []map[string]any{stream("hevc-opus", "hev1", "opus", 720, 2300), choices[3]}},
		{"Compatibility", "Best", "unknown", []map[string]any{{"vcodec": "unknown", "acodec": "unknown", "height": 720, "ext": "mp4", "url": "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(codecSample("unknown", "avc1", "mp4a"))}}},
		{"Compatibility", "Best", "vp9", choices[2:4]},
		{"Compatibility", "Best", "av1", choices[3:4]},
		{"Compatibility", "720p", "vp9", []map[string]any{choices[0], stream("vp9", "vp09.00.41.08", "mp4a", 720, 2500)}},
		{"Compatibility", "Best", "opus", []map[string]any{
			stream("opus", "avc1.640028", "none", 1080, 3400),
			stream("opus-audio", "none", "opus", 0, 140),
			choices[1],
		}},
		{"Efficiency", "Best", "av1", choices},
		{"Efficiency", "Best", "hevc", choices[:2]},
		{"Efficiency", "Best", "avc", choices[:1]},
		{"Efficiency", "720p", "low", choices},
		{"Efficiency", "Best", "fallback", []map[string]any{
			{"format_id": "other", "vcodec": "unknown", "acodec": "mp4a", "height": 360, "ext": "mp4", "url": "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(codecSample("fallback", "avc1", "mp4a"))},
		}},
		{"Efficiency", "Best", "split", []map[string]any{stream("split", "avc1", "none", 720, 400), stream("aac", "none", "mp4a", 0, 128)}},
		{"Efficiency", "Best", "vp9", choices[:3]},
		{"Automatic", "Best", "ranked", ranked},
		{"Efficiency", "Best", "vp9", ranked},
		{"Compatibility", "Best", "low", choices[2:]},
		{"Compatibility", "Best", "low", append(audioChoices[1:], choices[4])},
		{"Efficiency", "Best", "vp9", []map[string]any{choices[2], stream("avc4k", "avc1", "mp4a", 2160, 10000)}},
		{"Compatibility", "Best", "split", []map[string]any{
			stream("split", "avc1.640028", "none", 1080, 3000),
			stream("vp9", "vp09.00.41.08", "none", 2160, 8000),
			stream("aac", "none", "mp4a.40.2", 0, 128),
			stream("opus", "none", "opus", 0, 256),
		}},
		{"Highest bitrate", "720p", "low", choices},
		{"Compatibility", "720p", "low", choices},
		{"Efficiency", "720p", "vp9", append(slices.Clone(choices), stream("vp9", "vp09.00.41.08", "mp4a", 720, 2400))},
		{"Highest bitrate", "Best", "vp9", []map[string]any{choices[0], stream("vp9", "vp09.00.51.08", "mp4a", 720, 8000)}},
	} {
		t.Run(tc.mode+"/"+tc.want, func(t *testing.T) {
			loadFixture(t, map[string]any{
				"extractor": "generic", "extractor_key": "Generic", "id": "test", "title": "Test", "formats": tc.formats,
			})
			w, finish := downloadWindow(t)
			w.codec.SetSelected(tc.mode)
			w.quality.SetSelected(tc.quality)
			submitLink(t, w)
			finish()
			file := w.jobs[0].file
			payload, err := os.ReadFile(file)
			if err != nil || !bytes.Contains(payload, []byte("sample-"+tc.want+"!")) {
				t.Fatalf("wrong source stream for %s: %v", tc.want, err)
			}
			// Split sources have a video-only winning format. All combined
			// samples here originate in MP4 and must stay there.
			ext := ".mp4"
			for _, f := range tc.formats {
				if f["format_id"] == tc.want && f["acodec"] == "none" {
					switch tc.want {
					case "vp9":
						ext = ".mkv"
					case "opus":
						ext = ".mkv"
						checkVideoTracks(t, file, "mkv", "h264 opus matroska")
					case "split":
						checkVideoTracks(t, file, "mp4", "h264 aac mp4")
					}
				}
			}
			if tc.want == "vp9" {
				probe := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffprobe"+tools.ExecutableSuffix), "-v", "error", "-show_entries", "stream=codec_name:format=format_name", "-of", "csv=p=0", file)
				out, err := probe.Output()
				if err != nil || !bytes.Contains(out, []byte("vp9")) || (ext == ".mkv") != bytes.Contains(out, []byte("matroska")) {
					t.Fatal("unexpected VP9 container", ext, string(out), err)
				}
			}
			if filepath.Ext(file) != ext {
				t.Errorf("wanted %s, saved %s", ext, file)
			}
		})
	}
}

func TestDesktopCodecSubtitles(t *testing.T) {
	usePackagedTools(t)
	for _, tc := range []struct{ mode, id, video, audio, want string }{
		{"Automatic", "vp9", "vp09", "mp4a", "mp4 vp9 aac mov_text"},
		{"Automatic", "clean", "avc1", "mp4a", "mp4 h264 aac mov_text"},
		{"Automatic", "webm", "vp09", "opus", "webm vp9 opus webvtt"},
		{"Highest bitrate", "vp9", "vp09", "mp4a", "mp4 vp9 aac mov_text"},
		{"Efficiency", "vp9", "vp09", "mp4a", "mp4 vp9 aac mov_text"},
		{"Compatibility", "vp9", "vp09", "mp4a", "mp4 vp9 aac mov_text"},
		{"Compatibility", "clean", "avc1", "mp4a", "mp4 h264 aac mov_text"},
		{"Compatibility", "opus", "avc1", "opus", "mp4 h264 opus mov_text"},
	} {
		t.Run(tc.mode+"/"+tc.id, func(t *testing.T) {
			data := codecSample(tc.id, tc.video, tc.audio)
			ext := "mp4"
			if tc.id == "webm" {
				ext = "webm"
				data = sampleContainer(t, data, ext)
			}
			loadFixture(t, map[string]any{
				"extractor": "generic", "extractor_key": "Generic", "id": "subtitles", "title": "Embedded", "ext": ext,
				"vcodec": tc.video, "acodec": tc.audio, "height": 360,
				"url":       "data:video/" + ext + ";base64," + base64.StdEncoding.EncodeToString(data),
				"subtitles": map[string]any{"en": []map[string]string{{"ext": "srt", "data": "1\n00:00:00,000 --> 00:00:00,750\nHello\n\n"}}},
			})
			w, finish := downloadWindow(t)
			w.codec.SetSelected(tc.mode)
			selectLanguages(t, w, "en")
			submitLink(t, w)
			finish()
			path := w.jobs[0].file
			if filepath.Ext(path) != "."+ext {
				t.Fatal("changed container", path)
			}
			probe := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffprobe"+tools.ExecutableSuffix), "-v", "error", "-show_entries", "stream=codec_name:stream_tags=language:format=format_name", "-of", "csv=p=0", path)
			out, err := probe.Output()
			for _, want := range strings.Fields(tc.want + " eng") {
				if err != nil || !strings.Contains(string(out), want) {
					t.Fatalf("expected %s in saved video: %q, %v", want, out, err)
				}
			}
		})
	}
}

// Missing codec or height metadata must not exclude the only source.
// Even a video with no accompanying audio can be a valid download.
func TestDesktopSparseVideo(t *testing.T) {
	usePackagedTools(t)
	for _, profile := range ytdlp.CodecFormats {
		for _, audio := range []string{"mp4a", "none"} {
			t.Run(profile+"/"+audio, func(t *testing.T) {
				data := codecSample("sparse", "avc1", audio)
				loadFixture(t, map[string]any{
					"extractor": "generic", "extractor_key": "Generic", "id": "sparse", "title": "Sparse",
					"ext": "mp4", "vcodec": "unknown", "acodec": audio,
					"url": "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(data),
				})
				w, finish := downloadWindow(t)
				w.codec.SetSelected(profile)
				w.quality.SetSelected("720p")
				submitLink(t, w)
				finish()
				out, err := os.ReadFile(w.jobs[0].file)
				if err != nil || !bytes.Equal(out, data) {
					t.Fatal("lost original source", err)
				}
			})
		}
	}
}

// Complete files must stay in their source containers, even when the
// profile would choose a different container for two separate streams.
func TestDesktopOriginalVideo(t *testing.T) {
	usePackagedTools(t)
	for _, tc := range []struct{ ext, video, audio string }{
		{"mp4", "vp09", "mp4a"},
		{"mp4", "avc1", "opus"},
		{"webm", "vp09", "opus"},
		{"mkv", "avc1", "mp4a"},
		{"mov", "avc1", "mp4a"},
	} {
		t.Run(tc.ext+"/"+tc.video, func(t *testing.T) {
			data := codecSample("source", tc.video, tc.audio)
			if tc.ext != "mp4" {
				data = sampleContainer(t, data, tc.ext)
			}
			loadFixture(t, map[string]any{
				"extractor": "generic", "extractor_key": "Generic", "id": "original", "title": "Original",
				"ext": tc.ext, "vcodec": tc.video, "acodec": tc.audio, "height": 720,
				"url": "data:video/" + tc.ext + ";base64," + base64.StdEncoding.EncodeToString(data),
			})
			w, finish := downloadWindow(t)
			w.codec.SetSelected("Efficiency")
			submitLink(t, w)
			finish()
			file := w.jobs[0].file
			out, err := os.ReadFile(file)
			if err != nil || filepath.Ext(file) != "."+tc.ext || !bytes.Equal(data, out) {
				t.Fatalf("original %s file was changed: %s (%v)", tc.ext, file, err)
			}
		})
	}
}

func TestDesktopOriginalAudioContainer(t *testing.T) {
	usePackagedTools(t)
	data := codecSample("opus", "none", "opus")
	loadFixture(t, map[string]any{
		"extractor": "generic", "extractor_key": "Generic", "id": "test", "title": "Test", "ext": "m4a", "vcodec": "none", "acodec": "opus",
		"url": "data:audio/mp4;base64," + base64.StdEncoding.EncodeToString(data),
	})
	w, finish := downloadWindow(t)
	w.media.SetSelected("Audio")
	w.codec.SetSelected("Automatic")
	submitLink(t, w)
	finish()
	path := w.jobs[0].file
	if filepath.Ext(path) != ".mka" {
		t.Fatalf("wanted original Opus in MKA, got %q", path)
	}
	probe := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffprobe"+tools.ExecutableSuffix), "-v", "error", "-show_entries", "stream=codec_name:format=format_name", "-of", "default=nw=1:nk=1", path)
	out, err := probe.Output()
	if err != nil || !slices.Equal(strings.Fields(string(out)), []string{"opus", "matroska,webm"}) {
		t.Fatalf("expected Matroska audio: %q, %v", out, err)
	}
}

// The provider advertises only the first audio stream. Check that a
// second Opus stream and embedded MP4 captions survive intact.
func TestDesktopSecondaryAudio(t *testing.T) {
	usePackagedTools(t)
	dir := t.TempDir()
	files := map[string][]byte{
		"primary.mp4":   codecSample("clean", "avc1", "mp4a"),
		"secondary.mp4": codecSample("opus", "none", "opus"),
		"captions.srt":  []byte("1\n00:00:00,000 --> 00:00:00,750\nHello\n\n"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffmpeg"+tools.ExecutableSuffix), "-v", "error", "-nostdin", "-i", "primary.mp4", "-i", "secondary.mp4", "-i", "captions.srt", "-map", "0:v", "-map", "0:a", "-map", "1:a", "-map", "2:s", "-c", "copy", "-c:s", "mov_text", "movie.mp4")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	data, err := os.ReadFile(filepath.Join(dir, "movie.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	loadFixture(t, map[string]any{
		"extractor": "generic", "extractor_key": "Generic", "id": "multi", "title": "Movie", "ext": "mp4", "vcodec": "avc1", "acodec": "mp4a",
		"url": "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(data),
	})
	w, finish := downloadWindow(t)
	w.codec.SetSelected("Compatibility")
	submitLink(t, w)
	finish()
	path := w.jobs[0].file
	checkVideoTracks(t, path, "mp4", "h264 aac opus mov_text mp4")
}

func sampleContainer(t *testing.T, mp4 []byte, ext string) []byte {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "source.mp4"), mp4, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffmpeg"+tools.ExecutableSuffix), "-nostdin", "-v", "error", "-i", "source.mp4", "-c", "copy", "source."+ext)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	data, err := os.ReadFile(filepath.Join(dir, "source."+ext))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Adding subtitles must preserve the original video container.
func TestDesktopSourceContainer(t *testing.T) {
	usePackagedTools(t)
	mp4 := codecSample("source", "avc1", "mp4a")
	mkv := sampleContainer(t, mp4, "mkv")
	for _, tc := range []struct{ profile, ext, subs, want string }{
		{"Automatic", "mkv", "", "h264 aac matroska"},
		{"Compatibility", "mkv", "", "h264 aac matroska"},
		{"Automatic", "mkv", "en", "h264 aac webvtt matroska"},
		{"Compatibility", "mkv", "en", "h264 aac webvtt matroska"},
		{"Highest bitrate", "mp4", "en", "h264 aac mov_text mp4"},
	} {
		t.Run(tc.profile+"/"+tc.ext+"/"+tc.subs, func(t *testing.T) {
			data, mime := mkv, "video/x-matroska"
			if tc.ext == "mp4" {
				data, mime = mp4, "video/mp4"
			}
			loadFixture(t, map[string]any{
				"extractor": "generic", "extractor_key": "Generic", "id": "source", "title": "Source", "ext": tc.ext,
				"vcodec": "avc1", "acodec": "mp4a", "height": 360,
				"url":       "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data),
				"subtitles": map[string]any{"en": []map[string]string{{"ext": "srt", "data": "1\n00:00:00,000 --> 00:00:00,750\nHello\n\n"}}},
			})
			w, finish := downloadWindow(t)
			w.codec.SetSelected(tc.profile)
			if tc.subs != "" {
				selectLanguages(t, w, tc.subs)
			}
			submitLink(t, w)
			finish()
			checkVideoTracks(t, w.jobs[0].file, tc.ext, tc.want)
		})
	}
}

func TestDesktopSplitSource(t *testing.T) {
	usePackagedTools(t)
	for _, tc := range []struct{ ext, video, audio, want string }{
		{"webm", "vp09", "opus", "vp9 opus webvtt matroska"},
		{"mkv", "avc1", "mp4a", "h264 aac mov_text mp4"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			video := sampleContainer(t, codecSample("split", tc.video, "none"), tc.ext)
			audio := codecSample("audio", "none", tc.audio)
			audioExt := "mp4"
			if tc.audio == "opus" {
				audioExt = "webm"
				audio = sampleContainer(t, audio, audioExt)
			}
			loadFixture(t, map[string]any{
				"extractor": "generic", "extractor_key": "Generic", "id": "split", "title": "Split",
				"subtitles": map[string]any{"en": []map[string]string{{"ext": "srt", "data": "1\n00:00:00,000 --> 00:00:00,750\nHello\n\n"}}},
				"formats": []map[string]any{
					{"format_id": "video", "vcodec": tc.video, "acodec": "none", "ext": tc.ext, "height": 720, "url": "data:video/" + tc.ext + ";base64," + base64.StdEncoding.EncodeToString(video)},
					{"format_id": "audio", "vcodec": "none", "acodec": tc.audio, "ext": audioExt, "url": "data:audio/" + audioExt + ";base64," + base64.StdEncoding.EncodeToString(audio)},
				}})
			w, finish := downloadWindow(t)
			w.codec.SetSelected("Compatibility")
			selectLanguages(t, w, "en")
			submitLink(t, w)
			finish()
			wantExt := "mkv"
			if tc.audio == "mp4a" {
				wantExt = "mp4"
			}
			checkVideoTracks(t, w.jobs[0].file, wantExt, tc.want)
		})
	}
}

func checkVideoTracks(t *testing.T, path, ext, want string) {
	t.Helper()
	probe := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffprobe"+tools.ExecutableSuffix), "-v", "quiet", "-show_entries", "stream=codec_name:format=format_name", "-of", "default=nw=1:nk=1", path)
	out, err := probe.Output()
	// ffprobe reports a comma-separated list of aliases for the demuxer.
	tracks := strings.Fields(string(out))
	expected := strings.Fields(want)
	last := len(expected) - 1
	if err != nil || filepath.Ext(path) != "."+ext || len(tracks) != len(expected) || !slices.Equal(tracks[:last], expected[:last]) || !slices.Contains(strings.Split(tracks[last], ","), expected[last]) {
		t.Fatalf("wanted %s in .%s, got %q in %s: %v", want, ext, out, path, err)
	}
}

// Make provider ranking, codec efficiency, and bitrate favor different tracks.
func TestDesktopAudioStreams(t *testing.T) {
	usePackagedTools(t)
	audio := func(id, ext, codec string, rate, quality int, data []byte) map[string]any {
		return map[string]any{"format_id": id, "ext": ext, "acodec": codec, "vcodec": "none", "abr": rate, "quality": quality,
			"url": "data:audio/" + ext + ";base64," + base64.StdEncoding.EncodeToString(data)}
	}
	mp3Path := filepath.Join(t.TempDir(), "native.mp3")
	cmd := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffmpeg"+tools.ExecutableSuffix), "-v", "error", "-i", "pipe:0", "-c:a", "libmp3lame", mp3Path)
	cmd.Stdin = bytes.NewReader(silentWAV(t))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	native, err := os.ReadFile(mp3Path)
	if err != nil {
		t.Fatal(err)
	}
	mp3 := audio("native", "mp3", "mp3", 128, 1, native)
	opus := audio("speech", "webm", "opus", 96, 5, sampleContainer(t, codecSample("speech", "none", "opus"), "webm"))
	aac := audio("music", "m4a", "mp4a.40.2", 256, 1, codecSample("music", "none", "mp4a"))
	wav := audio("wav", "wav", "pcm_s16le", 705, 10, silentWAV(t))
	combined := map[string]any{"format_id": "combined", "ext": "mp4", "vcodec": "avc1", "acodec": "mp4a.40.2",
		"url": "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(codecSample("combined", "avc1", "mp4a"))}
	for _, tc := range []struct {
		profile, want string
		choices       []map[string]any
	}{
		{"Automatic", "opus", []map[string]any{opus, aac}},
		{"Highest bitrate", "aac", []map[string]any{opus, aac}},
		{"Compatibility", "mp3", []map[string]any{mp3, wav}},
		{"Efficiency", "opus", []map[string]any{aac, opus, wav}},
		{"Efficiency", "aac", []map[string]any{aac, wav}},
		{"Automatic", "aac", []map[string]any{combined}},
	} {
		t.Run(tc.profile+"/"+tc.want, func(t *testing.T) {
			loadFixture(t, map[string]any{"extractor": "generic", "extractor_key": "Generic", "id": "audio", "title": "Audio", "formats": tc.choices})
			w, finish := downloadWindow(t)
			w.media.SetSelected("Audio")
			w.codec.SetSelected(tc.profile)
			submitLink(t, w)
			finish()
			j := w.jobs[0]
			if tc.want == "mp3" {
				saved, err := os.ReadFile(j.file)
				if err != nil || !bytes.Equal(saved, native) {
					t.Fatal("compatible MP3 was re-encoded or a different stream was selected", err)
				}
			}
			probe := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffprobe"+tools.ExecutableSuffix), "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv=p=0", j.file)
			data, err := probe.Output()
			if err != nil || strings.TrimSpace(string(data)) != tc.want || !strings.Contains(j.description(), tc.profile) {
				t.Fatalf("wanted %s audio with %s, got %q (%v) %s", tc.want, tc.profile, data, err, j.description())
			}
		})
	}
}
