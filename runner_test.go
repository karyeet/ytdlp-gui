package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
)

// Run the test executable as a stand-in for yt-dlp so every OS exercises
// actual argument passing, pipes, cancellation and exit statuses.
func TestMain(m *testing.M) {
	if mode := os.Getenv("YTDLP_GUI_FIXTURE"); mode != "" && strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "yt-dlp" {
		os.Exit(fakeDownloader(mode))
	}
	os.Exit(m.Run())
}

func fakeDownloader(mode string) int {
	emit := func(key, path string) { value, _ := json.Marshal(path); fmt.Printf("%s:%s\n", key, value) }
	switch mode {
	case "save":
		emit("title", "My song")
		fmt.Println("progress:42%")
		path := filepath.Join(os.Getenv("SAVE"), "song.webm")
		if os.WriteFile(path, []byte("bytes"), 0600) != nil {
			return 2
		}
		emit("file", path)
	case "private":
		fmt.Fprintln(os.Stderr, "ERROR: private recording")
		return 1
	case "exit":
		return 3
	case "sleep":
		emit("title", "started")
		time.Sleep(30 * time.Second)
	case "track":
		emit("title", "Track")
		fmt.Println("progress:40%")
	case "cover":
		fixture := os.Getenv("FIXTURE")
		for _, arg := range os.Args {
			if !strings.HasPrefix(arg, "thumbnail:") {
				continue
			}
			path := filepath.Join(filepath.Dir(strings.TrimPrefix(arg, "thumbnail:")), "cover.png")
			file := filepath.Join(fixture, "fixture.png")
			data, err := os.ReadFile(file)
			if err != nil || os.WriteFile(path, data, 0600) != nil || os.WriteFile(filepath.Join(fixture, "path"), []byte(path), 0600) != nil {
				return 2
			}
			fmt.Println(`meta:{"height":720}`)
			fmt.Println("progress:45%")
			emit("file", file)
			return 0
		}
		return 2
	case "staged":
		fmt.Println("cover:NA")
		emit("cover", os.Getenv("STAGED_ART"))
		fmt.Println("progress:12%")
	case "isolation":
		args := os.Args
		if os.Getenv("DENO_NO_UPDATE_CHECK") != "1" || !strings.Contains(strings.Join(args, " "), "--no-js-runtimes --js-runtimes deno:") || os.Getenv("PATH") != filepath.Dir(args[0]) {
			return 5
		}
		if len(args) < 3 || args[len(args)-2] != "--" || args[len(args)-1] != os.Getenv("EXPECTED") {
			return 7
		}
		emit("title", "Song")
		fmt.Fprintln(os.Stderr, `title:"incorrect"`)
		emit("file", os.TempDir())
		emit("file", "../other")
		for _, path := range []string{"missing", "folder", "indirect"} {
			emit("file", filepath.Join(os.Getenv("SAVE"), path))
		}
	case "oversize":
		fmt.Print(strings.Repeat("x", 1200000))
	default:
		return 9
	}
	return 0
}

func stubTool(t *testing.T, mode string) string {
	t.Helper()
	dir := t.TempDir()
	name := "yt-dlp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.Link(self, path); err != nil {
		data, err := os.ReadFile(self)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("YTDLP_GUI_FIXTURE", mode)
	old := prepareTools
	prepareTools = func(context.Context, string) (toolset, error) {
		return toolset{ytdlp: path, deno: filepath.Join(dir, "deno"+executableSuffix)}, nil
	}
	t.Cleanup(func() { prepareTools = old })
	return path
}

func TestRunner(t *testing.T) {
	d := download{"https://example.org/test?a=b&z=1", filepath.Join(t.TempDir(), "Save here"), "Video", "Best", "Auto"}
	t.Setenv("PATH", t.TempDir())
	if err := d.run(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatal(err)
	}
	t.Setenv("SAVE", d.folder)
	stubTool(t, "save")
	j := item{}
	if err := d.run(t.Context(), j.update); err != nil {
		t.Fatal(err)
	}
	if j.status != "42%" || j.file != filepath.Join(d.folder, "song.webm") || j.title != "My song" {
		t.Errorf("unexpected stream: %+v", j)
	}
	if _, err := os.Stat(d.folder); err != nil {
		t.Fatal(err)
	}
	d.format = "MP4"
	if err := d.run(t.Context(), nil); err == nil {
		t.Fatal("no ffmpeg")
	}
	d.media, d.format = "Audio", "MP3"
	if err := d.run(t.Context(), nil); err == nil {
		t.Fatal("no ffmpeg")
	}
	d.format = "Original"
	stubTool(t, "private")
	if err := d.run(t.Context(), j.update); err == nil || err.Error() != "private recording" {
		t.Fatalf("lost message: %v", err)
	}
	stubTool(t, "exit")
	if err := d.run(t.Context(), j.update); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := d.run(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	d.folder = filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(d.folder, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.run(t.Context(), nil); err == nil {
		t.Fatal("file used as directory")
	}
}

func TestCancelSubprocess(t *testing.T) {
	stubTool(t, "sleep")
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	d := download{"https://example.org/test", t.TempDir(), "Video", "Best", "Auto"}
	err := d.run(ctx, func(p progress) {
		if p.title == "started" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel failed: %v", err)
	}
}

// The Fyne test driver normally executes worker callbacks immediately.
// Queue them for the test thread to match the desktop event loop.
type queuedDriver struct {
	fyne.Driver
	callbacks chan func()
}

func (d queuedDriver) DoFromGoroutine(f func(), wait bool) { d.callbacks <- f }

type queuedApp struct {
	fyne.App
	driver queuedDriver
}

func (a queuedApp) Driver() fyne.Driver { return a.driver }

func TestWorkerAdvancesQueue(t *testing.T) {
	stubTool(t, "track")
	w := desktop(t)
	callbacks := make(chan func(), 16)
	fyne.SetCurrentApp(queuedApp{w.app, queuedDriver{w.app.Driver(), callbacks}})
	defer fyne.SetCurrentApp(w.app)
	w.folder = t.TempDir()
	w.add("https://example.org/a")
	w.add("https://example.org/b")
	if w.jobs[1].state != waiting {
		t.Fatal("started jobs concurrently")
	}
	timeout := time.After(15 * time.Second)
	for w.jobs.busy() {
		select {
		case fn := <-callbacks:
			fn()
		case <-timeout:
			t.Fatal("queue stalled")
		}
	}
	for _, j := range w.jobs {
		if j.state != completed || j.title != "Track" {
			t.Fatalf("bad download: %+v", j)
		}
	}
}

func TestArtworkLifecycle(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "fixture.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 640, 240))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	t.Setenv("FIXTURE", dir)
	stubTool(t, "cover")
	d := download{"https://example.org/video", dir, "Video", "Best", "Auto"}
	var j item
	if err := d.run(t.Context(), func(p progress) {
		j.update(p)
		if p.status != "" && j.cover == nil {
			t.Error("thumbnail already available while downloading")
		}
	}); err != nil {
		t.Fatal(err)
	}
	if j.cover == nil || j.meta.Height != 720 || j.bytes == 0 {
		t.Fatal("missing output metadata")
	}
	path, err := os.ReadFile(filepath.Join(dir, "path"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(strings.TrimSpace(string(path))); !os.IsNotExist(err) {
		t.Fatal("leaked temporary artwork")
	}
}

func TestStagedArtwork(t *testing.T) {
	for _, outside := range []bool{false, true} {
		folder := t.TempDir()
		stage := folder
		if outside {
			stage = t.TempDir()
		}
		path := filepath.Join(stage, "staged.png")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, sampleCover(0)); err != nil {
			t.Fatal(err)
		}
		f.Close()
		t.Setenv("STAGED_ART", path)
		stubTool(t, "staged")
		d := download{"https://example.org/test", folder, "Video", "Best", "Auto"}
		var j item
		if err := d.run(t.Context(), j.update); err != nil {
			t.Fatal(err)
		}
		if (j.cover == nil) != outside || j.status != "12%" {
			t.Errorf("wrong staging result, outside=%t", outside)
		}
	}
}

func TestProcessIsolation(t *testing.T) {
	folder := t.TempDir()
	link := "https://example.org/?q=tea&sort=desc;price=$1"
	t.Setenv("EXPECTED", link)
	t.Setenv("SAVE", folder)
	stubTool(t, "isolation")
	if err := os.Mkdir(filepath.Join(folder, "folder"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(folder, "folder"), filepath.Join(folder, "indirect")); err != nil && runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	var j item
	d := download{link, folder, "Video", "Best", "Auto"}
	if err := d.run(t.Context(), j.update); err != nil {
		t.Fatal(err)
	}
	if j.file != "" || j.title != "Song" {
		t.Fatalf("unexpected subprocess output: %+v", j)
	}
}

func TestBoundedDiagnostics(t *testing.T) {
	var d diagnostics
	d.Write([]byte(strings.Repeat("x", 10000)))
	d.Write([]byte("ERROR: offline\n"))
	if len(d.tail) > 8192 || d.message() != "offline" {
		t.Fatal("expected a bounded error")
	}
}

func TestOversizedOutput(t *testing.T) {
	stubTool(t, "oversize")
	d := download{"https://example.org", t.TempDir(), "Video", "Best", "Auto"}
	if err := d.run(t.Context(), func(progress) {}); err == nil {
		t.Fatal("expected stream error")
	}
}

func TestConflictingOutput(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "unused")
	cmd.Stdout = os.Stdout
	d := download{folder: t.TempDir()}
	if err := d.runCommand(t.Context(), cmd, "", func(progress) { t.Error("unexpected output") }); err == nil || !strings.Contains(err.Error(), "Stdout") {
		t.Fatalf("missing output setup error: %v", err)
	}
}

func TestCloseWhileSearching(t *testing.T) {
	stubTool(t, "sleep")
	w := desktop(t)
	callbacks := make(chan func(), 16)
	fyne.SetCurrentApp(queuedApp{w.app, queuedDriver{w.app.Driver(), callbacks}})
	defer fyne.SetCurrentApp(w.app)
	w.folder = t.TempDir()
	w.add("https://example.org/first")
	w.add("https://example.org/second")
	w.search.SetText("started")
	next := func() {
		select {
		case callback := <-callbacks:
			callback()
		case <-time.After(12 * time.Second):
			t.Fatal("missing worker callback")
		}
	}
	next()
	if len(w.visible) != 1 || w.visible[0].title != "started" {
		t.Fatal("new title did not update search results")
	}
	w.closing = true
	w.jobs[0].cancel()
	next()
	if w.jobs[0].state != canceled || w.jobs[1].state != waiting {
		t.Fatal("close advanced the queue")
	}
	for _, win := range w.app.Driver().AllWindows() {
		if win == w.win {
			t.Fatal("window still open after worker shutdown")
		}
	}
}
