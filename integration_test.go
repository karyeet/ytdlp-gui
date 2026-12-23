//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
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
)

func TestStarterSignature(t *testing.T) {
	root := os.Getenv("BUNDLE")
	sums, err := os.ReadFile(filepath.Join(root, "SHA2-256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := os.ReadFile(filepath.Join(root, "SHA2-256SUMS.sig"))
	if err != nil {
		t.Fatal(err)
	}
	hash, stamp := (signedList{sums, signature}).verify(releaseKey(), assetName())
	if stamp != starterTime || !matches(filepath.Join(root, "tools", "yt-dlp"+downloaderSuffix), hash) {
		t.Fatal("starter mismatch", stamp, hash)
	}
}

// Test the shipped starter in isolation. A real user's signed update cache
// must not influence the result or be created by these tests.
func usePackagedTools(t *testing.T) {
	t.Helper()
	cache := t.TempDir()
	t.Setenv("HOME", cache)
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("XDG_CACHE_HOME", cache)
	previous, old, oldUpdates := bundleDir, packagedHashes, updates
	t.Cleanup(func() { bundleDir, packagedHashes, updates = previous, old, oldUpdates })
	bundleDir = filepath.Join(os.Getenv("BUNDLE"), "tools")
	packagedHashes = os.Getenv("BUNDLE_HASHES")
	updates.checked = true
}

// Exercise the package with no network beyond the loopback media fixture.
func TestLocalDownload(t *testing.T) {
	usePackagedTools(t)
	var resumed atomic.Bool
	payload := bytes.Repeat([]byte("test video payload"), 4096)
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
	d := download{server.URL + "/watch", t.TempDir(), "Video", "Best", "MP4", "en"}
	if runtime.GOOS == "windows" {
		embeddedFixture(t, payload, "video/mp4", "mp4")
	}
	var gotTitle, gotProgress, gotCover, gotHeight bool
	var file string
	err := d.run(ctx, func(p progress) {
		gotCover = gotCover || p.cover != nil
		gotHeight = gotHeight || p.meta.Height == 360
		if p.status != "" && !gotCover {
			t.Error("missing thumbnail during download")
		}

		gotTitle = gotTitle || p.title != "" && p.file == ""
		gotProgress = gotProgress || strings.Contains(p.status, "%")
		if p.file != "" {
			file = p.file
		}
	})
	if err != nil {
		t.Fatal("local fixture download failed", err)
	}
	if !gotHeight || !gotCover || !gotTitle || !gotProgress || filepath.Dir(file) != d.folder {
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
		if err := prepareWork(work); err != nil {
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
	for _, tc := range []struct{ format, ext, codec string }{
		{"MP3", ".mp3", "mp3"},
		{"M4A", ".m4a", "aac"},
		{"Original", ".wav", "pcm_s16le"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			w, finish := downloadWindow(t)
			w.media.SetSelected("Audio")
			w.format.SetSelected(tc.format)
			submitLink(t, w)
			finish()
			j := w.jobs[0]
			out, err := os.ReadFile(j.file)
			if err != nil || filepath.Ext(j.file) != tc.ext || len(out) < 128 ||
				(tc.format == "MP3" && (len(out) < 1000 || !bytes.HasPrefix(out, []byte("ID3")))) ||
				(tc.format == "Original" && !bytes.Equal(out, silentWAV(t))) {
				t.Fatal("invalid audio output", err, len(out))
			}
			probe := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffprobe"+executableSuffix), "-v", "error", "-select_streams", "a", "-show_entries", "stream=codec_name", "-of", "csv=p=0", j.file)
			if data, err := probe.CombinedOutput(); err != nil || strings.TrimSpace(string(data)) != tc.codec {
				t.Fatalf("expected %s audio: %s, %v", tc.codec, data, err)
			}
		})
	}
}

// Run each bundled executable through the same launcher as a download.
// Only fixed version queries are logged, never user URLs or traffic.
func TestSandboxStartup(t *testing.T) {
	dir := filepath.Join(os.Getenv("BUNDLE"), "tools")
	tools, err := verifyBundle(dir, t.TempDir(), os.Getenv("BUNDLE_HASHES"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"yt-dlp", "deno", "ffmpeg", "ffprobe"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			work := filepath.Join(base, "work")
			if err := os.Mkdir(work, 0700); err != nil {
				t.Fatal(err)
			}
			staged, err := stageTools(tools, base)
			if err != nil {
				t.Fatal(err)
			}
			bin := filepath.Dir(staged.deno)
			flag := "--version"
			if name == "ffmpeg" || name == "ffprobe" {
				flag = "-version"
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(bin, name+executableSuffix), flag)
			cmd.Dir = work
			cmd.Env = cleanEnvironment(bin, work)
			var diag diagnostics
			cmd.Stderr = &diag
			pipe, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer pipe.Close()
			wait, err := startTool(ctx, cmd)
			if err != nil {
				t.Fatal(err)
			}
			n, _ := io.Copy(io.Discard, pipe)
			if err := wait(); err != nil || n == 0 {
				t.Fatalf("sandbox startup: %v: %s", err, displayText(string(diag.tail)))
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
	cmd := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffmpeg"+executableSuffix), "-v", "error", "-i", "pipe:0", "-c:a", "aac", input)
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
		format, subs string
		want         []string
	}{
		{"MP4", "en", []string{"eng"}},
		{"MKV", "en, es", []string{"eng", "spa"}},
		{"MP4", "es", []string{"spa"}},
		{"MP4", "de", nil},
		{"MKV", "", nil},
	} {
		t.Run(tc.format+"/"+tc.subs, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			w, finish := downloadWindow(t)
			w.format.SetSelected(tc.format)
			selectLanguages(t, w, tc.subs)
			submitLink(t, w)
			finish()
			j := w.jobs[0]
			entries, err := os.ReadDir(w.folder)
			if err != nil || len(entries) != 1 || filepath.Ext(j.file) != "."+strings.ToLower(tc.format) {
				t.Fatal("unexpected output", entries, j.file, err)
			}
			probe := exec.CommandContext(ctx, filepath.Join(bundleDir, "ffprobe"+executableSuffix), "-v", "error", "-select_streams", "s", "-show_entries", "stream_tags=language", "-of", "csv=p=0", j.file)
			out, err := probe.CombinedOutput()
			got := strings.Fields(string(out))
			slices.Sort(got)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("subtitle languages %q, want %v: %v", out, tc.want, err)
			}
		})
	}
}
