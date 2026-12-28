//go:build integration

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/karyeet/ytdlp-gui/internal/tools"
)

// Drive the same controls, worker callbacks, disk queue, sandbox and bundled
// binaries as a download. Only the display and the media source are fixtures.
func downloadWindow(t *testing.T) (*window, func()) {
	t.Helper()
	w := desktop(t)
	w.folder = t.TempDir()
	w.store = openTestQueue(t, t.TempDir())
	step := eventLoop(t, w)
	return w, func() {
		t.Helper()
		for w.jobs.busy() {
			step()
		}
		for _, j := range w.jobs {
			if j.state != completed || !j.canDeleteFile() {
				t.Fatalf("download did not finish: %s", j.status)
			}
		}
		if entries, err := os.ReadDir(w.store.partials); err != nil || len(entries) != 0 {
			t.Fatalf("left partial files after success: %v, %v", entries, err)
		}
	}
}

func submitLink(t *testing.T, w *window) {
	t.Helper()
	w.entry.SetText("https://example.invalid/watch")
	test.Tap(button(t, w.win.Content(), "Go"))
	if len(w.jobs) != 1 || w.entry.Text != "" {
		t.Fatal("Go did not submit exactly one download")
	}
}

func TestDesktopQueue(t *testing.T) {
	usePackagedTools(t)
	payload := codecSample("movie", "avc1", "mp4a")
	embeddedFixture(t, payload, "video/mp4", "mp4")
	w, finish := downloadWindow(t)
	clip := test.NewClipboard()
	w.win = clipWindow{w.win, clip}
	original := filepath.Join(w.folder, "Local test [fixture].mp4")
	if err := os.WriteFile(original, []byte("user original"), 0600); err != nil {
		t.Fatal(err)
	}
	enterLimit(w, "2")
	clip.SetContent(strings.Repeat("https://example.invalid/watch\r\n", 3))
	test.Tap(button(t, w.win.Content(), "Paste Link"))
	if len(w.jobs) != 3 || w.jobs.running() != 2 || w.jobs[2].state != waiting {
		t.Fatal("batch did not respect the parallel limit")
	}
	finish()
	for _, j := range w.jobs {
		if j.cover == nil || j.meta.Height != 360 || j.Subtitles != "" || j.Format != "Auto" {
			t.Fatal("missing artwork, resolution or wrong defaults")
		}
	}
	w.jobs = nil
	w.restoreQueue()
	if len(w.jobs) != 3 || w.parallel.Text != "2" {
		t.Fatal("lost queue or limit on restart")
	}
	test.Tap(button(t, w.win.Content(), theme.MoveDownIcon().Name()))
	test.Tap(button(t, w.win.Content(), "Finished"))
	test.Tap(button(t, w.win.Content(), theme.SearchIcon().Name()))
	w.search.SetText("-2.mp4")
	if len(w.visible) != 1 || !strings.HasSuffix(w.visible[0].file, "[fixture]-2.mp4") {
		t.Fatal("could not identify the second copy")
	}
	test.Tap(button(t, w.list, theme.DeleteIcon().Name()))
	choice := removalChoice(w)
	if choice == nil || choice.Checked {
		t.Fatal("no opt-in deletion for the restored copy")
	}
	test.Tap(choice)
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Delete file"))
	test.Tap(button(t, w.win.Content(), theme.HomeIcon().Name()))
	if len(w.visible) != 2 || w.search.Text != "" {
		t.Fatal("home did not restore the two remaining downloads")
	}
	test.Tap(button(t, w.win.Content(), "Clear finished"))
	jobs, _, err := w.store.load()
	if err != nil || len(jobs) != 0 {
		t.Fatal("cleared rows returned on restart", err)
	}
	checkFile(t, original, "user original")
	for _, suffix := range []string{"-1", "-3"} {
		checkFile(t, filepath.Join(w.folder, "Local test [fixture]"+suffix+".mp4"), string(payload))
	}
	if _, err := os.Stat(filepath.Join(w.folder, "Local test [fixture]-2.mp4")); !os.IsNotExist(err) {
		t.Fatal("selected file survived deletion", err)
	}
}

func TestDesktopRetry(t *testing.T) {
	usePackagedTools(t)
	payload := codecSample("recovered", "avc1", "mp4a")
	embeddedFixture(t, payload, "video/mp4", "mp4")
	// Make the first attempt read a missing input. The actual yt-dlp process
	// must fail, release its slot and run again on the real backoff timer.
	command := downloaderCommand
	var attempts atomic.Int32
	downloaderCommand = func(ctx context.Context, work, path string, args ...string) *exec.Cmd {
		cmd := command(ctx, work, path, args...)
		if attempts.Add(1) == 1 {
			cmd.Args[len(cmd.Args)-1] = filepath.Join(work, "absent.info.json")
		}
		return cmd
	}
	w := desktop(t)
	w.folder = t.TempDir()
	w.store = openTestQueue(t, t.TempDir())
	step := eventLoop(t, w)
	test.Tap(w.retryDefault)
	started := time.Now()
	submitLink(t, w)
	j := w.jobs[0]
	for j.state == active {
		step()
	}
	if j.state != retrying || j.attempts != 1 || w.jobs.running() != 0 {
		t.Fatal("missing scheduled retry", j.status)
	}
	due := j.retryAt
	if due < started.Add(5*time.Second).UnixMilli() {
		t.Fatal("first retry was not backed off")
	}
	for j.state == retrying {
		step()
	}
	if time.Now().UnixMilli() < due {
		t.Fatal("retry ran early")
	}
	for w.jobs.busy() {
		step()
	}
	if j.state != completed || attempts.Load() != 2 {
		t.Fatal("failed to recover", j.status)
	}
	checkFile(t, j.file, string(payload))
}

func selectLanguages(t *testing.T, w *window, languages string) {
	t.Helper()
	if w.subtitles.Selected != "None" {
		t.Fatal("subtitles should default to None")
	}
	if languages != "" {
		w.subtitles.SetSelected("Languages")
		entry := w.win.Canvas().Focused().(*widget.Entry)
		entry.SetText(languages)
		test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Apply"))
	}
}

// Exercise real cancellation, durable partials, and HTTP Range negotiation.
// AppContainer's loopback restriction stays in effect on Windows.
func TestDesktopPauseResume(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("AppContainer blocks loopback. Windows exercises resume with the process fixture")
	}
	usePackagedTools(t)
	data := paddedMP4(2 << 20)
	var resumed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/watch":
			out.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(out, `<html><head><title>Stream</title></head><body><video src="http://%s/stream.mp4"></video></body></html>`, r.Host)
		case "/stream.mp4":
			out.Header().Set("Content-Type", "video/mp4")
			if r.Method == http.MethodHead || r.Header.Get("Range") != "" {
				if r.Method == http.MethodGet && r.Header.Get("Range") != "bytes=0-" {
					resumed.Store(true)
				}
				http.ServeContent(out, r, "stream.mp4", time.Time{}, bytes.NewReader(data))
				return
			}
			out.Header().Set("Content-Length", fmt.Sprint(len(data)))
			for off := 0; off < len(data); off += 16384 {
				if _, err := out.Write(data[off : off+16384]); err != nil {
					return
				}
				out.(http.Flusher).Flush()
				time.Sleep(50 * time.Millisecond)
			}
		default:
			http.NotFound(out, r)
		}
	}))
	defer server.Close()
	w := desktop(t)
	step := eventLoop(t, w)
	root := t.TempDir()
	w.store = openTestQueue(t, root)
	w.folder = t.TempDir()
	w.entry.SetText(server.URL + "/watch")
	test.Tap(button(t, w.win.Content(), "Go"))
	j := w.jobs[0]
	work := w.store.work(j.id)
	// The first speed sample can arrive before yt-dlp flushes any bytes.
	// Pause only once there is a nonempty partial to resume from.
transfer:
	for j.state == active {
		step()
		files, _ := os.ReadDir(work)
		for _, entry := range files {
			if info, err := entry.Info(); err == nil && strings.HasSuffix(entry.Name(), ".part") && info.Size() > 0 && strings.Contains(j.status, "/s | ETA") {
				break transfer
			}
		}
	}
	markup := test.RenderToMarkup(w.win.Canvas())
	if j.state != active || !strings.Contains(markup, "ETA") || !strings.Contains(markup, "/2.1MB") {
		t.Fatal("missing speed, ETA or total size during the throttled download", j.status)
	}
	test.Tap(button(t, w.list, "Pause"))
	for w.jobs.busy() {
		step()
	}
	entries, err := os.ReadDir(work)
	if j.state != paused || err != nil || len(entries) != 1 || !strings.HasSuffix(entries[0].Name(), ".part") {
		t.Fatalf("expected just a resumable partial: %s, %v, %v", j.status, entries, err)
	}
	w.store.lock.Close()
	w.store = openTestQueue(t, root)
	w.jobs = nil
	w.restoreQueue()
	test.Tap(button(t, w.list, "Resume"))
	for w.jobs.busy() {
		step()
	}
	got, err := os.ReadFile(w.jobs[0].file)
	if !resumed.Load() || w.jobs[0].state != completed || err != nil || !bytes.Equal(got, data) {
		t.Fatal("missing HTTP range resume or damaged media", w.jobs[0].status, err)
	}
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Fatal("resumed download left scratch files", err)
	}
}

func TestDesktopToolIntegrity(t *testing.T) {
	usePackagedTools(t)
	// Only corrupt a disposable substitute directory, never the real bundle.
	bundleDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(bundleDir, tools.BundledName("yt-dlp")), []byte("tampered"), 0700); err != nil {
		t.Fatal(err)
	}
	w := desktop(t)
	w.folder = t.TempDir()
	w.store = openTestQueue(t, t.TempDir())
	step := eventLoop(t, w)
	test.Tap(w.retryDefault)
	submitLink(t, w)
	for w.jobs[0].state == active {
		step()
	}
	j := w.jobs[0]
	if j.state != failed || j.attempts != 0 || !strings.Contains(j.status, "failed verification") {
		t.Fatalf("tampering should fail without retries: %s", j.status)
	}
	if !strings.Contains(test.RenderToMarkup(w.win.Canvas()), "verification") {
		t.Fatal("integrity failure was not visible in the queue")
	}
	for _, path := range []string{w.folder, w.store.partials} {
		if files, err := os.ReadDir(path); err != nil || len(files) != 0 {
			t.Fatal("unexpected output from an unverified tool", files, err)
		}
	}
}

// Manually selected in Actions only. Use Blender's Big Buck Bunny (CC BY)
// at a capped resolution. Never print downloader traffic or signed media URLs.
func TestLiveYouTube(t *testing.T) {
	if os.Getenv("LIVE_YOUTUBE") != "1" {
		t.Skip("manual public-site test")
	}
	usePackagedTools(t)
	w := desktop(t)
	w.folder = t.TempDir()
	w.store = openTestQueue(t, t.TempDir())
	step := eventLoop(t, w)
	w.quality.SetSelected("360p")
	w.entry.SetText("https://www.youtube.com/watch?v=YE7VzlLtp-4")
	test.Tap(button(t, w.win.Content(), "Go"))
	if len(w.jobs) != 1 {
		t.Fatal("link did not reach the queue")
	}
	j := w.jobs[0]
	for w.jobs.busy() {
		step()
	}
	if j.state != completed {
		t.Fatal("YouTube download failed:", liveFailureReason(j.status))
	}
	if !j.canDeleteFile() {
		t.Fatal("saved file identity could not be verified")
	}
	ext := filepath.Ext(j.file)
	if (ext != ".mp4" && ext != ".mkv") || j.bytes == 0 {
		t.Fatal("expected a nonempty MP4 or MKV")
	}
	probe := exec.CommandContext(t.Context(), filepath.Join(bundleDir, "ffprobe"+tools.ExecutableSuffix),
		"-v", "error", "-show_entries", "stream=codec_type,codec_name,height", "-of", "json", j.file)
	out, err := probe.Output()
	var result struct {
		Streams []struct {
			Type   string `json:"codec_type"`
			Codec  string `json:"codec_name"`
			Height int
		}
	}
	if err != nil || json.Unmarshal(out, &result) != nil {
		t.Fatal("could not inspect downloaded media")
	}
	audio, height := false, 0
	for _, stream := range result.Streams {
		switch stream.Type {
		case "audio":
			audio = true
		case "video":
			if stream.Codec == "vp9" && ext != ".mkv" {
				t.Fatal("VP9 was saved outside MKV")
			}
			if stream.Height <= 0 || stream.Height > 360 {
				t.Fatal("video does not respect the quality selection")
			}
			height = stream.Height
		}
	}
	if !audio || height == 0 {
		t.Fatal("expected both video and audio")
	}
	t.Logf("Verified download with audio and %dp video (%d bytes)", height, j.bytes)
}

// Downloader messages may include signed media URLs. Only emit fixed labels.
func liveFailureReason(status string) string {
	s := strings.ToLower(status)
	switch {
	case strings.Contains(s, "sign in") || strings.Contains(s, "not a bot"):
		return "YouTube requested a sign-in or bot check"
	case strings.Contains(s, "http error 429"):
		return "HTTP 429 (rate limited)"
	case strings.Contains(s, "http error 403"):
		return "HTTP 403 (forbidden)"
	case strings.Contains(s, "requested format"):
		return "requested format unavailable"
	case strings.Contains(s, "video unavailable"):
		return "video unavailable"
	case strings.HasPrefix(s, "download sandbox:"):
		return "sandbox startup failed"
	case strings.Contains(s, "failed verification"):
		return "bundled tool verification failed"
	case strings.Contains(s, "postprocessing:"):
		return "media postprocessing failed"
	default:
		return "unclassified download error"
	}
}

func TestDesktopLiveDiagnostics(t *testing.T) {
	const sensitive = " https://example.invalid/video?token=private"
	for _, tc := range []struct{ status, want string }{
		{"Sign in to confirm you’re not a bot", "YouTube requested a sign-in or bot check"},
		{"HTTP Error 429: Too Many Requests", "HTTP 429 (rate limited)"},
		{"HTTP Error 403: Forbidden", "HTTP 403 (forbidden)"},
		{"Requested format is not available", "requested format unavailable"},
		{"Video unavailable", "video unavailable"},
		{"Download sandbox: failed", "sandbox startup failed"},
		{"ffmpeg failed verification", "bundled tool verification failed"},
		{"Postprocessing: ffmpeg returned an error", "media postprocessing failed"},
		{"unrecognized error", "unclassified download error"},
	} {
		if got := liveFailureReason(tc.status + sensitive); got != tc.want {
			t.Errorf("incorrect or unsafe diagnostic for %q", tc.status)
		}
	}
}
