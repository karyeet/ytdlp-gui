package desktop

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
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"

	"github.com/karyeet/ytdlp-gui/internal/tools"
	"github.com/karyeet/ytdlp-gui/internal/validate"
	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

// Run the test executable as a stand-in for yt-dlp so every OS exercises
// actual argument passing, pipes, cancellation and exit statuses.
func TestMain(m *testing.M) {
	// The sandboxed probe fixture only writes a response. Do not start a
	// nested Go test runner inside the Windows AppContainer.
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "ffprobe" && len(os.Args) == 2 && os.Args[1] == "probe-fixture" {
		os.Stdout.Write(probeFixture("vp9", "opus"))
		os.Exit(0)
	}
	if mode := os.Getenv("YTDLP_GUI_FIXTURE"); mode != "" && strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "yt-dlp" {
		os.Exit(fakeDownloader(mode))
	}
	os.Exit(m.Run())
}

func fakeDownloader(mode string) int {
	emit := func(key, path string) { value, _ := json.Marshal(path); fmt.Printf("%s:%s\n", key, value) }
	if os.Args[slices.Index(os.Args, "--paths")+1] != "." {
		return 8
	}
	work, _ := os.Getwd()
	if mode == "merge" {
		fmt.Println("split:yes")
	} else {
		fmt.Println("split:no")
	}
	save := func() int {
		name := "song.mp4"
		if mode == "wrongformat" {
			name = "song.webm"
		}
		if mode == "track" {
			name = filepath.Base(os.Args[len(os.Args)-1]) + ".mp4"
		}
		path := filepath.Join(work, name)
		if os.WriteFile(path, []byte("bytes"), 0600) != nil {
			return 2
		}
		emit("file", path)
		return 0
	}
	switch mode {
	case "resume":
		if !slices.Contains(os.Args, "--continue") || !slices.Contains(os.Args, "--part") {
			return 3
		}
		part := "song.mp4.part"
		b, err := os.ReadFile(part)
		if os.IsNotExist(err) {
			if os.WriteFile(part, []byte("first"), 0600) != nil {
				return 4
			}
			fmt.Println("progress:50%")
			time.Sleep(45 * time.Second)
			return 5
		}
		if string(b) != "first" || os.WriteFile("song.mp4", append(b, "second"...), 0600) != nil {
			return 6
		}
		emit("file", filepath.Join(work, "song.mp4"))
		return 0
	case "execfile":
		self, err := os.ReadFile(os.Args[0])
		if err != nil {
			return 7
		}
		path := filepath.Join(work, "download"+tools.ExecutableSuffix)
		if err := os.WriteFile(path, self, 0700); err != nil {
			return 6
		}
		if err := exec.Command(path, "-test.run=^$").Start(); err == nil {
			return 5
		}
		return save()
	case "boundary", "badext", "missing", "partial", "duplicate", "nosave":
		fail := func(msg string) int { fmt.Fprintln(os.Stderr, "ERROR:", msg); return 2 }
		if mode == "boundary" {
			if _, ok := os.LookupEnv("PRIVATE_CANARY"); ok {
				return fail("inherited secret")
			}
			if work == os.Getenv("SAVE") || runtime.GOOS != "windows" && !validate.Inside(work, os.TempDir()) && work != os.TempDir() {
				return fail("unconfined output or temporary directory")
			}
			{
				if _, err := os.ReadFile(filepath.Join(os.Getenv("SAVE"), "unrelated.txt")); err == nil {
					return fail("read neighboring file")
				}
				if os.WriteFile(filepath.Join(os.Getenv("SAVE"), "escape"), nil, 0600) == nil {
					return fail("wrote outside scratch")
				}
				if os.WriteFile(filepath.Join(filepath.Dir(os.Args[0]), "unexpected"), nil, 0600) == nil {
					return fail("modified tools")
				}
			}
			emit("title", work)
		}
		path := filepath.Join(work, "song.mp4")
		if mode == "badext" {
			path = filepath.Join(work, "run.exe")
		}
		if mode != "missing" {
			if os.WriteFile(path, []byte("downloaded"), 0600) != nil {
				return fail("write failed")
			}
		}
		if mode != "nosave" {
			emit("file", path)
		}
		if mode == "duplicate" {
			emit("file", path)
		}
		if mode == "partial" {
			return 3
		}
	case "command":
		if err := exec.Command("/bin/true").Run(); err == nil {
			return 5
		}
		return save()
	case "save", "wrongformat", "merge":
		emit("title", "My song")
		fmt.Println("progress:42%")
		return save()
	case "unavailable":
		fmt.Fprintln(os.Stderr, "ERROR: Requested format is not available.")
		return 1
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
		return save()
	case "cover":

		for _, arg := range os.Args {
			if !strings.HasPrefix(arg, "thumbnail:") {
				continue
			}
			path := filepath.Join(work, "cover.png")
			if !writeCover(path) {
				return 2
			}
			emit("title", path)
			fmt.Println(`meta:{"height":720}`)
			fmt.Println("progress:45%")
			return save()
		}
		return 2
	case "staged":
		fmt.Println("cover:NA")
		path := os.Getenv("STAGED_ART")
		if path == "" {
			path = filepath.Join(work, "staged.png")
			if !writeCover(path) {
				return 2
			}
		}
		if validate.Inside(work, path) {
			path = filepath.Base(path)
		}
		emit("cover", path)
		fmt.Println("progress:12%")
		return save()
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

func writeCover(path string) bool {
	f, err := os.Create(path)
	if err != nil {
		return false
	}
	defer f.Close()
	return png.Encode(f, image.NewRGBA(image.Rect(0, 0, 640, 240))) == nil
}

// The downloader fixture writes short marker strings. Supply the matching
// probe result for tests that exercise queue and subprocess behavior.
func stubTool(t *testing.T, mode string) string {
	t.Helper()
	old := mediaTool
	t.Cleanup(func() { mediaTool = old })
	mediaTool = func(_ context.Context, _, _, tool string, _ ...string) ([]byte, error) {
		if tool != "ffprobe" {
			return nil, errors.New("unexpected conversion of fixture")
		}
		return probeFixture("h264", "aac"), nil
	}
	return stubDownloader(t, mode)
}

func stubDownloader(t *testing.T, mode string) string {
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
	{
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
	oldEnv := toolEnvironment
	toolEnvironment = func(dir, work string) []string {
		env := tools.Environment(dir, work)
		for _, key := range []string{"YTDLP_GUI_FIXTURE", "SAVE", "STAGED_ART", "EXPECTED"} {
			env = append(env, key+"="+os.Getenv(key))
		}
		return append(env, "GOCOVERDIR="+work)
	}
	t.Cleanup(func() { toolEnvironment = oldEnv })
	for _, name := range []string{"ffmpeg", "ffprobe", "deno"} {
		if err := os.WriteFile(filepath.Join(dir, name+tools.ExecutableSuffix), []byte("stub"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := prepareTools
	prepareTools = func(context.Context, string) (tools.Paths, error) {
		return tools.Paths{YTDLP: path, FFmpeg: filepath.Join(dir, "ffmpeg"+tools.ExecutableSuffix), Deno: filepath.Join(dir, "deno"+tools.ExecutableSuffix)}, nil
	}
	t.Cleanup(func() { prepareTools = old })
	return path
}

func TestRunner(t *testing.T) {
	d := download{Link: "https://example.org/test?a=b&z=1", Folder: filepath.Join(t.TempDir(), "Save here"), Media: "Video", Quality: "Best", Format: "MP4"}
	t.Setenv("PATH", t.TempDir())
	if err := d.run(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatal(err)
	}
	t.Setenv("SAVE", d.Folder)
	stubTool(t, "save")
	j := item{}
	if err := d.run(t.Context(), j.update); err != nil {
		t.Fatal(err)
	}
	if j.status != "42%" || j.file != filepath.Join(d.Folder, "song.mp4") || j.title != "My song" {
		t.Errorf("unexpected stream: %+v", j)
	}
	if _, err := os.Stat(d.Folder); err != nil {
		t.Fatal(err)
	}
	d.Media, d.Format = "Audio", "MP3"
	if _, err := ytdlp.Request(d).Arguments(""); err == nil {
		t.Fatal("no ffmpeg")
	}
	d.Format = "Original"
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
	d.Folder = filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(d.Folder, []byte("keep me"), 0600); err != nil {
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
	d := download{Link: "https://example.org/test", Folder: t.TempDir(), Media: "Video", Quality: "Best", Format: "MP4"}
	err := d.run(ctx, func(p ytdlp.Progress) {
		if p.Title == "started" {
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
	stubTool(t, "cover")
	d := download{Link: "https://example.org/video", Folder: dir, Media: "Video", Quality: "Best", Format: "MP4"}
	var j item
	if err := d.run(t.Context(), func(p ytdlp.Progress) {
		j.update(p)
		if p.Status != "" && j.cover == nil {
			t.Error("thumbnail already available while downloading")
		}
	}); err != nil {
		t.Fatal(err)
	}
	if j.cover == nil || j.meta.Height != 720 || j.bytes == 0 {
		t.Fatal("missing output metadata")
	}
	if _, err := os.Stat(j.title); !os.IsNotExist(err) {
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
		if outside {
			t.Setenv("STAGED_ART", path)
		} else {
			t.Setenv("STAGED_ART", "")
		}
		stubTool(t, "staged")
		d := download{Link: "https://example.org/test", Folder: folder, Media: "Video", Quality: "Best", Format: "MP4"}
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
	d := download{Link: link, Folder: folder, Media: "Video", Quality: "Best", Format: "MP4"}
	if err := d.run(t.Context(), j.update); err == nil {
		t.Fatal("invalid files accepted")
	}
	if j.file != "" || j.title != "Song" {
		t.Fatalf("unexpected subprocess output: %+v", j)
	}
}

func TestOversizedOutput(t *testing.T) {
	stubTool(t, "oversize")
	d := download{Link: "https://example.org", Folder: t.TempDir(), Media: "Video", Quality: "Best", Format: "MP4"}
	if err := d.run(t.Context(), func(ytdlp.Progress) {}); err == nil {
		t.Fatal("expected stream error")
	}
}

func TestConflictingOutput(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "unused")
	cmd.Stdout = os.Stdout
	d := download{Folder: t.TempDir()}
	if err := d.runCommand(t.Context(), cmd, "", "", func(ytdlp.Progress) { t.Error("unexpected output") }); err == nil || !strings.Contains(err.Error(), "Stdout") {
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
	if w.jobs[0].state != waiting || w.jobs[1].state != waiting {
		t.Fatal("close advanced the queue")
	}
	for _, win := range w.app.Driver().AllWindows() {
		if win == w.win {
			t.Fatal("window still open after worker shutdown")
		}
	}
}

func TestVideoOutputMismatch(t *testing.T) {
	stubTool(t, "wrongformat")
	d := download{Link: "https://example.org/test", Folder: t.TempDir(), Media: "Video", Quality: "Best", Format: "MP4", Subtitles: "en,.*"}
	if err := d.run(t.Context(), func(ytdlp.Progress) {}); err == nil || !strings.Contains(err.Error(), "language codes") {
		t.Fatal("invalid subtitle selector not rejected", err)
	}
	d.Subtitles = ""
	if err := d.run(t.Context(), func(ytdlp.Progress) {}); err == nil || !strings.Contains(err.Error(), "container") {
		t.Fatal("WebM reported as MP4", err)
	}
	if files, err := os.ReadDir(d.Folder); err != nil || len(files) != 0 {
		t.Fatal("published unexpected format", files, err)
	}
}
