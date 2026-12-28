package desktop

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func TestSearchAndOrder(t *testing.T) {
	w := desktop(t)
	w.jobs = queue{
		{download: download{Media: "Video"}, title: "Summer", state: active},
		{download: download{Media: "Video"}, title: "Winter in Berlin", state: waiting},
		{download: download{Media: "Audio"}, title: "Winter sounds", state: waiting},
	}
	w.refresh()
	root := w.win.Content()
	test.Tap(button(t, root, theme.SearchIcon().Name()))
	if !w.search.Visible() {
		t.Fatal("search hidden")
	}
	w.search.SetText(" WINter ")
	if len(w.visible) != 2 {
		t.Fatal("search should ignore case and surrounding space")
	}
	test.Tap(button(t, root, theme.MoveDownIcon().Name()))
	if w.visible[0].title != "Winter sounds" || w.jobs[0].title != "Summer" {
		t.Fatal("view order must not reorder downloads")
	}
	test.Tap(button(t, root, "Video"))
	if len(w.visible) != 1 || w.visible[0].title != "Winter in Berlin" {
		t.Fatal("type and search should intersect")
	}
	w.search.SetText("missing")
	if !w.placeholder.Visible() || !strings.Contains(strings.ToLower(w.empty.Text), "match") {
		t.Fatal("wrong empty state")
	}
	test.Tap(button(t, root, theme.SearchIcon().Name()))
	if len(w.visible) != 2 || w.search.Visible() {
		t.Fatal("hidden search must not filter")
	}
}

func TestRowActions(t *testing.T) {
	w := desktop(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w.jobs = queue{{state: active, cancel: cancel}, {state: waiting}}
	w.refresh()
	r := newRow().(*row)
	w.list.UpdateItem(1, r)
	test.Tap(r.action)
	if w.jobs[1].state != canceled || !w.jobs.busy() {
		t.Fatal("cancel queued")
	}
	w.list.UpdateItem(1, r)
	test.Tap(r.action)
	if w.jobs[1].state != waiting {
		t.Fatal("retry")
	}
	w.list.UpdateItem(0, r)
	test.Tap(r.action)
	if ctx.Err() == nil {
		t.Fatal("active job still running")
	}
	w.jobs[0].finish(errors.New("unavailable"))
	if w.jobs[0].state != failed || w.jobs[0].status != "unavailable" {
		t.Fatal("lost failure")
	}
	w.jobs[1].state = canceled
	if w.jobs.busy() {
		t.Fatal("queue should be idle")
	}
	w.jobs[0].state = completed
	w.jobs[0].Folder = t.TempDir()
	var opened string
	watchFolderOpen(t, w, func(path string) error { opened = path; return nil })
	w.list.UpdateItem(0, r)
	test.Tap(r.action)
	if opened != w.jobs[0].Folder {
		t.Fatal("did not open this download's folder")
	}
}

func TestRowMetadata(t *testing.T) {
	j := item{download: download{Media: "Video", Quality: "Best", Format: "Auto"}, title: "Rivers", state: completed, status: "Saved"}
	_, err := ytdlp.ReadProgress(strings.NewReader("meta:broken\n"+`meta:{"duration_string":"4:31","height":1080,"fps":29.97,"uploader":"Travel diaries"}`+"\nfile:\"/tmp/river.mp4\"\n"), j.update)
	if err != nil {
		t.Fatal(err)
	}
	line := j.description()
	for _, field := range []string{"4:31", "1080p", "MP4", "Travel diaries", "fps"} {
		if !strings.Contains(line, field) {
			t.Errorf("missing %s in %s", field, line)
		}
	}
	if strings.Contains(line, "  ·  Auto  ·  ") || strings.Contains(line, "Best") {
		t.Fatal("show actual format and resolution when known")
	}
	j.Media = "Audio"
	if line = j.description(); strings.Contains(line, "fps") || strings.Contains(line, "1080p") {
		t.Error("video details in audio row")
	}
}

func TestRowShowsSavedProfile(t *testing.T) {
	w := desktop(t)
	w.win.Resize(fyne.NewSize(800, 540))
	w.codec.SetSelected("Efficiency")
	j := &item{
		state: completed, title: "Music", file: "Music.mkv",
		download: download{Media: "Video", Codec: "Compatibility", Format: "Auto", Quality: "Best"},
		meta:     ytdlp.Metadata{Uploader: strings.Repeat("uploader ", 40)},
	}
	w.jobs = queue{j}
	w.refresh()
	rendered := test.RenderToMarkup(w.win.Canvas())
	if !strings.Contains(rendered, "Compatibility") || !strings.Contains(rendered, "MKV") || strings.Contains(j.description(), "Efficiency") {
		t.Fatal("missing saved profile or final container", j.description())
	}
	j.Media = "Audio"
	j.file = "Music.mp3"
	if line := j.description(); !strings.Contains(line, "Compatibility") || !strings.Contains(line, "MP3") || strings.Contains(line, "fps") {
		t.Fatal("missing audio profile or output format", line)
	}
	j.Format = "Original"
	if strings.Contains(j.description(), "Compatibility") {
		t.Fatal("old audio request inherited an unused profile")
	}
}

func TestProgressFitsBesideLongMetadata(t *testing.T) {
	w := desktop(t)
	w.win.Resize(fyne.NewSize(800, 540))
	j := &item{state: active, title: "Video", download: download{Media: "Video", Format: "MP4"}, meta: ytdlp.Metadata{
		Duration: "1:43:04", Height: 1040, FPS: 24, Uploader: strings.Repeat("Long uploader ", 20),
	}}
	_, err := ytdlp.ReadProgress(strings.NewReader(`transfer:{"downloaded_bytes":400000000,"total_bytes":1400000000,"speed":1000000}`), j.update)
	if err != nil {
		t.Fatal(err)
	}
	w.jobs = queue{j}
	w.refresh()
	if !strings.Contains(test.RenderToMarkup(w.win.Canvas()), "ETA 16:40 | 400MB/1.4GB") {
		t.Fatal("download size is clipped", j.description())
	}
}

func TestArtwork(t *testing.T) {
	dir := t.TempDir()
	if loadCover(dir) != nil {
		t.Fatal("missing thumbnail")
	}
	path := filepath.Join(dir, "cover.png")
	if err := os.WriteFile(path, []byte("bad image"), 0600); err != nil {
		t.Fatal(err)
	}
	if loadCover(dir) != nil {
		t.Fatal("corrupt thumbnail")
	}
	img := image.NewRGBA(image.Rect(0, 0, 512, 384))
	img.Set(10, 10, color.White)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	cover := loadCover(dir)
	if cover == nil || cover.Bounds().Dx() > 192 || cover.Bounds().Dy() > 108 {
		t.Fatal("queue should only retain a small preview")
	}
}

func TestUpdateBanner(t *testing.T) {
	w := desktop(t)
	if w.banner.Visible() {
		t.Fatal("unexpected banner")
	}
	w.showUpdate("v2.0.0")
	if !w.banner.Visible() {
		t.Fatal("update hidden")
	}
	test.Tap(button(t, w.banner, theme.CancelIcon().Name()))
	if w.banner.Visible() {
		t.Fatal("dismiss failed")
	}
}

func TestThumbnailFollowsRow(t *testing.T) {
	w := desktop(t)
	j := &item{download: download{Media: "Video"}}
	j.update(ytdlp.Progress{Cover: image.NewRGBA(image.Rect(0, 0, 160, 90))})
	w.jobs = queue{j, {download: download{Media: "Audio"}}}
	w.refresh()
	r := newRow().(*row)
	w.list.UpdateItem(0, r)
	if !r.cover.Visible() || !r.icon.Visible() {
		t.Fatal("video thumbnail needs a play indicator")
	}
	w.list.UpdateItem(1, r)
	if r.cover.Visible() || !r.icon.Visible() || r.cover.Image != nil {
		t.Fatal("recycled row kept previous thumbnail")
	}
}

type clipWindow struct {
	fyne.Window
	clip fyne.Clipboard
}

func (w clipWindow) Clipboard() fyne.Clipboard { return w.clip }

func TestPasteWhileFiltering(t *testing.T) {
	w := desktop(t)
	clip := test.NewClipboard()
	w.win = clipWindow{w.win, clip}
	w.jobs = queue{{state: active}}
	w.refresh()
	test.Tap(button(t, w.win.Content(), "Finished"))
	w.entry.SetText("draft")
	clip.SetContent("https://example.org/paste")
	test.Tap(button(t, w.win.Content(), "Paste Link"))
	if len(w.jobs) != 2 || w.jobs[1].Link != clip.Content() || w.entry.Text != "draft" || w.filter != "All" {
		t.Fatal("paste lost the draft or hid the new item")
	}
}

func TestFailedRowWrapsAndReflows(t *testing.T) {
	w := desktop(t)
	// A long filename has no convenient word boundaries. The OS error at
	// the end must still be readable without opening the details dialog.
	path := "C:\\Downloads\\" + strings.Repeat("recording_", 18) + ".mp4"
	broken := &item{state: failed, title: "Concert", status: "open " + path + ": file already exists"}
	w.jobs = queue{broken, {state: completed, title: "Other"}}

	rows := make(map[int]*row)
	update := w.list.UpdateItem
	w.list.UpdateItem = func(id int, obj fyne.CanvasObject) {
		update(id, obj)
		rows[id] = obj.(*row)
	}
	w.refresh()
	check := func(id int) float32 {
		t.Helper()
		r := rows[id]
		if r == nil || r.detail.Text != broken.description() {
			t.Fatal("missing error message")
		}
		if !strings.Contains(test.RenderToMarkup(w.win.Canvas()), "exists") {
			t.Fatal("the trailing reason was truncated")
		}
		if r.Size().Height < r.MinSize().Height || r.detail.Size().Height < r.detail.MinSize().Height {
			t.Fatalf("error clipped: row %v needs %v, text %v needs %v",
				r.Size(), r.MinSize(), r.detail.Size(), r.detail.MinSize())
		}
		return r.Size().Height
	}

	narrow := check(0)
	compact := rows[1].Size().Height
	if narrow <= compact {
		t.Fatal("long error needs a taller row")
	}
	w.win.Resize(fyne.NewSize(1800, 540))
	if wide := check(0); wide >= narrow {
		t.Fatalf("wider window did not reclaim space: %v to %v", narrow, wide)
	}
	w.win.Resize(fyne.NewSize(900, 540))
	if check(0) != narrow {
		t.Fatal("narrowing the window did not rewrap the error")
	}
	w.search.SetText("Other")
	if rows[0].Size().Height != compact || rows[0].detail.Size().Height >= compact {
		t.Fatal("filtering left a tall row or overlapping text")
	}
	w.search.SetText("")
	if check(0) != narrow {
		t.Fatal("clearing the filter did not restore the wrapped error")
	}
	w.reverse = true
	w.refresh()
	if check(1) != narrow || rows[0].Size().Height != compact || rows[0].detail.Wrapping != fyne.TextWrapOff {
		t.Fatal("sorting moved the error without moving its height or wrapping")
	}
	broken.state, broken.status = active, "Starting..."
	w.refresh()
	if rows[1].Size().Height != compact || rows[1].detail.Wrapping != fyne.TextWrapOff {
		t.Fatal("retry left the row expanded")
	}
}
