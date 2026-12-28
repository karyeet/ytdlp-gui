package desktop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/karyeet/ytdlp-gui/internal/localfs"
	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func eventLoop(t *testing.T, w *window) func() {
	callbacks := make(chan func(), 128)
	fyne.SetCurrentApp(queuedApp{w.app, queuedDriver{w.app.Driver(), callbacks}})
	t.Cleanup(func() { fyne.SetCurrentApp(w.app) })
	return func() {
		select {
		case fn := <-callbacks:
			fn()
		case <-time.After(30 * time.Second):
			t.Fatal("worker stalled")
		}
	}
}

func enterLimit(w *window, value string) {
	w.parallel.SetText(value)
	w.parallel.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
}

func TestParallelInput(t *testing.T) {
	w := desktop(t)
	w.store = openTestQueue(t, t.TempDir())
	if !strings.Contains(test.RenderToMarkup(w.win.Canvas()), "Parallel downloads") {
		t.Error("missing Parallel downloads label")
	}
	if w.parallel.Validator != nil || w.parallel.ActionItem != nil {
		t.Error("the limit field should not show a validation icon")
	}
	if w.parallel.Text != "1" {
		t.Fatal("expected a default of one")
	}
	w.win.Canvas().Focus(w.parallel)
	w.parallel.SetText("125")
	w.win.Canvas().Focus(w.entry)
	assertLimit := func() {
		t.Helper()
		_, limit, err := w.store.load()
		if err != nil || limit != 125 || w.parallel.Text != "125" {
			t.Fatalf("saved %d, displayed %q, error %v", limit, w.parallel.Text, err)
		}
	}
	assertLimit()
	for _, bad := range []string{"", "0", "-5", "12.3", "abc", strings.Repeat("9", 30)} {
		w.parallel.SetText(bad)
		w.saveQueue()
		w.parallel.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
		assertLimit()
	}
}

func TestParallelLimit(t *testing.T) {
	stubTool(t, "save")
	w := desktop(t)
	step := eventLoop(t, w)
	w.folder = t.TempDir()
	enterLimit(w, "12")
	for range 20 {
		w.add("https://example.org/video")
	}
	for i, j := range w.jobs {
		if (i < 12) != (j.state == active) {
			t.Fatalf("unexpected state at %d", i)
		}
	}
	enterLimit(w, "2")
	if w.jobs.running() != 12 {
		t.Fatal("lowering limit stopped a worker")
	}
	for w.jobs.running() > 2 {
		step()
	}
	if w.jobs[12].state != waiting {
		t.Fatal("started job above new limit")
	}
	enterLimit(w, "4")
	if w.jobs.running() != 4 {
		t.Fatal("increase did not fill slots")
	}
	for w.jobs.busy() {
		step()
		if w.jobs.running() > 4 {
			t.Fatal("exceeded limit")
		}
	}
	for _, j := range w.jobs {
		if j.state != completed {
			t.Fatal(j.status)
		}
		checkFile(t, j.file, "bytes")
	}

	// Completion order is nondeterministic. Select by the saved name, never
	// by the position in which the worker started.
	w.search.SetText("song-12.mp4")
	if len(w.visible) != 1 || w.visible[0].file != filepath.Join(w.folder, "song-12.mp4") {
		t.Fatal("could not isolate the numbered download")
	}
	test.Tap(button(t, w.list, theme.DeleteIcon().Name()))
	test.Tap(removalChoice(w))
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Delete file"))
	if _, err := os.Stat(filepath.Join(w.folder, "song-12.mp4")); !os.IsNotExist(err) || len(w.jobs) != 19 {
		t.Fatal("did not remove the selected parallel download", err)
	}
	checkFile(t, filepath.Join(w.folder, "song.mp4"), "bytes")
	for _, j := range w.jobs {
		checkFile(t, j.file, "bytes")
	}
}

func TestCloseAllWorkers(t *testing.T) {
	w := desktop(t)
	a, cancelA := context.WithCancel(t.Context())
	b, cancelB := context.WithCancel(t.Context())
	defer cancelA()
	defer cancelB()
	w.jobs = queue{{state: active, cancel: cancelA}, {state: waiting}, {state: active, cancel: cancelB}}
	w.close()
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), theme.ConfirmIcon().Name()))
	if a.Err() == nil || b.Err() == nil || !w.closing {
		t.Fatal("not all workers stopped")
	}
	w.finished(w.jobs[0], context.Canceled)
	if w.jobs.running() != 1 || w.jobs[1].state != waiting {
		t.Fatal("queued job started during shutdown")
	}
	w.finished(w.jobs[2], context.Canceled)
	if w.jobs[0].state != waiting || w.jobs[2].state != waiting {
		t.Fatal("lost interrupted jobs")
	}
}

func openTestQueue(t *testing.T, root string) *queueStore {
	t.Helper()
	s, err := openQueue(root, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.lock.Close() })
	return s
}

func TestRestartQueue(t *testing.T) {
	root := t.TempDir()
	w := desktop(t)
	w.store = openTestQueue(t, root)
	if _, err := openQueue(root, root); err == nil {
		t.Fatal("two writers opened the queue")
	}
	enterLimit(w, "25")
	d := download{Link: "https://example.org/watch?v=1", Folder: t.TempDir(), Media: "Video", Quality: "720p", Format: "MKV", Subtitles: "en, fr"}
	done := savedDownload(t)
	done.id = newID()
	d.Folder = done.Folder
	done.download = d
	done.cover = sampleCover(0)
	done.meta = ytdlp.Metadata{Uploader: "Artist"}
	w.jobs = queue{done, {id: newID(), download: d, state: active}, {id: newID(), download: d, state: waiting}, {id: newID(), download: d, state: failed, status: "offline"}, {id: newID(), download: d, state: paused}, {id: newID(), download: d, state: canceled}}
	w.saveQueue()
	w.store.lock.Close()
	w.store = openTestQueue(t, root)
	w.parallel.SetText("1")
	w.jobs = nil
	w.restoreQueue()
	d.Format = "Auto" // Old MKV preferences no longer override the source container.
	if len(w.jobs) != 6 || w.parallel.Text != "25" || w.jobs[1].download != d || w.jobs[1].state != waiting || w.jobs[2].state != waiting || w.jobs[3].status != "offline" || w.jobs[4].state != paused || w.jobs[5].state != canceled {
		t.Fatal("incomplete restore")
	}
	if j := w.jobs[0]; j.file != done.file || !j.canDeleteFile() || j.cover == nil || j.meta != done.meta {
		t.Fatal("lost completed media")
	}
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), theme.CancelIcon().Name()))
	if w.jobs[1].state != paused || w.jobs[2].state != paused {
		t.Fatal("declined startup resume")
	}
	if err := os.WriteFile(done.file, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	w.restoreQueue()
	if w.jobs[0].canDeleteFile() || !strings.Contains(w.jobs[0].description(), "missing or changed") {
		t.Fatal("offered deletion of changed file")
	}
	test.Tap(button(t, w.win.Content(), "Clear finished"))
	w.restoreQueue()
	if len(w.jobs) != 4 {
		t.Fatal("forgot cleared rows")
	}
	checkFile(t, done.file, "replacement")
}

func TestPauseAcrossRestart(t *testing.T) {
	stubTool(t, "resume")
	w := desktop(t)
	step := eventLoop(t, w)
	root := t.TempDir()
	w.store = openTestQueue(t, root)
	w.folder = t.TempDir()
	w.add("https://example.org/a")
	for w.jobs[0].status != "50%" && w.jobs.busy() {
		step()
	}
	j := w.jobs[0]
	r := newRow().(*row)
	w.list.UpdateItem(0, r)
	if r.action.Text != "Pause" {
		t.Fatal("missing pause", j.status)
	}
	test.Tap(r.action)
	for w.jobs.busy() {
		step()
	}
	work := w.store.work(j.id)
	checkFile(t, filepath.Join(work, "song.mp4.part"), "first")
	if j.state != paused {
		t.Fatal("job not paused")
	}
	w.store.lock.Close()
	w.store = openTestQueue(t, root)
	w.jobs = nil
	w.restoreQueue()
	w.list.UpdateItem(0, r)
	if r.action.Text != "Resume" {
		t.Fatal("missing resume")
	}
	test.Tap(r.action)
	for w.jobs.busy() {
		step()
	}
	if w.jobs[0].state != completed {
		t.Fatal(w.jobs[0].status)
	}
	checkFile(t, w.jobs[0].file, "firstsecond")
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Fatal("left scratch after completion")
	}
}

func TestBatchPaste(t *testing.T) {
	w := desktop(t)
	clip := test.NewClipboard()
	w.win = clipWindow{w.win, clip}
	w.jobs = queue{{state: active}}
	clip.SetContent(strings.Repeat("https://example.org/a\r\n", 20))
	test.Tap(button(t, w.win.Content(), "Paste Link"))
	if len(w.jobs) != 21 || w.jobs[1].id == w.jobs[2].id {
		t.Fatal("need 20 independent jobs")
	}
	w.add("https://example.org/test\n--exec")
	if len(w.jobs) != 21 {
		t.Fatal("accepted an invalid batch")
	}
}

func TestCorruptQueue(t *testing.T) {
	root := t.TempDir()
	w := desktop(t)
	s := openTestQueue(t, root)
	w.store = s
	entry := savedItem{ID: newID(), Link: "https://example.org", Folder: root, Media: "Video", Format: "MP4", Quality: "Best"}
	for _, bad := range []savedQueue{{Limit: 0}, {Limit: -1}, {Limit: 1, Jobs: []savedItem{entry, entry}}, {Limit: 1, Jobs: []savedItem{{ID: "../../wrong"}}}} {
		data, _ := json.Marshal(bad)
		if err := os.WriteFile(s.path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.load(); err == nil {
			t.Fatal("unsafe restore")
		}
	}
	if err := os.WriteFile(s.path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	w.restoreQueue()
	w.saveQueue()
	checkFile(t, s.path, "{")
	if w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("silent corrupt queue")
	}
}

func TestStorageFailures(t *testing.T) {
	root := t.TempDir()
	if _, err := openQueue("", root); err == nil {
		t.Fatal("relative queue path")
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := localfs.QueueDir(file); err == nil {
		t.Fatal("accepted regular file")
	}
	if _, err := openQueue(file, root); err == nil {
		t.Fatal("invalid config")
	}
	if err := os.MkdirAll(filepath.Join(root, "ytdlp-gui", "queue.lock"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := openQueue(root, root); err == nil {
		t.Fatal("invalid lock")
	}
	w := desktop(t)
	w.store = &queueStore{path: root, partials: file + "\x00"}
	if _, _, err := w.store.load(); err == nil {
		t.Fatal("invalid queue")
	}
	w.saveQueue()
	if w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("silent save failure")
	}
	w.discard(&item{id: newID()})
	info, _ := os.Stat(root)
	if fileIdentity(file, info) != "" || fileIdentity(file+"missing", info) != "" {
		t.Fatal("wrong file identity")
	}
}

func TestPartialSafety(t *testing.T) {
	stubTool(t, "save")
	root := t.TempDir()
	work := filepath.Join(root, "job")
	if err := localfs.PrepareWork(work); err != nil {
		t.Fatal(err)
	}
	d := download{Link: "https://example.org", Folder: root, Media: "Video", Quality: "Best", Format: "MP4"}
	if d.runWithWork(t.Context(), work, nil) == nil {
		t.Fatal("cache as destination")
	}
	d.Folder = t.TempDir()
	if d.runWithWork(t.Context(), filepath.Join(root, "gone", "scratch"), nil) == nil {
		t.Fatal("invalid work root")
	}
	for _, name := range []string{"a.mp4.part", "a.mp4.ytdl", "a.f140.m4a", "a.mp4.part-Frag10", "unsafe.exe", "a.mp4"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte("bytes"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if localfs.TrimWork(filepath.Join(work, "unsafe.exe")) == nil {
		t.Fatal("file as directory")
	}
	if err := localfs.TrimWork(work); err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(work)
	if len(files) != 4 {
		t.Fatal("unexpected retained files", files)
	}
	if _, err := os.Stat(filepath.Join(work, "unsafe.exe")); !os.IsNotExist(err) {
		t.Fatal("retained executable")
	}
}

func TestRemovePausedDownload(t *testing.T) {
	w := desktop(t)
	w.store = openTestQueue(t, t.TempDir())
	j := &item{id: newID(), state: paused}
	work := w.store.work(j.id)
	if err := localfs.PrepareWork(work); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.mp4.part"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	w.jobs = queue{j}
	w.confirmRemove(j)
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Remove from queue"))
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Fatal("left partial download")
	}
	jobs, _, err := w.store.load()
	if err != nil || len(jobs) != 0 {
		t.Fatal("removed row was persisted", err)
	}
}
