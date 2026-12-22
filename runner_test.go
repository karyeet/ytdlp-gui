//go:build linux || darwin

package main

import (
	"context"
	"errors"
	"fyne.io/fyne/v2"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stubTool(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "yt-dlp"), []byte("#!/bin/sh\n"+script+"\n"), 0755); err != nil {
		t.Fatal(err)
	}
}

func TestRunner(t *testing.T) {
	d := download{"https://example.org/test?a=b&z=1", filepath.Join(t.TempDir(), "Save here"), "Video", "Best", "Auto"}
	t.Setenv("PATH", t.TempDir())
	if err := d.run(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatal(err)
	}
	stubTool(t, `echo 'title:My song'
echo 'progress:42%'
echo 'file:/music/song.webm'`)
	j := item{}
	if err := d.run(t.Context(), j.update); err != nil {
		t.Fatal(err)
	}
	if j.status != "42%" || j.file != "/music/song.webm" || j.title != "My song" {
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
	stubTool(t, "echo 'ERROR: private recording' >&2; exit 1")
	if err := d.run(t.Context(), j.update); err == nil || err.Error() != "private recording" {
		t.Fatalf("lost message: %v", err)
	}
	stubTool(t, "exit 3")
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
	stubTool(t, "echo 'title:started'; /bin/sleep 15")
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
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
	stubTool(t, "echo 'title:Track'; echo 'progress:40%'; echo 'file:/tmp/track.mp4'")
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
	timeout := time.After(5 * time.Second)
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
	stubTool(t, `for arg in "$@"; do
 case "$arg" in
   thumbnail:*) cover=${arg#thumbnail:}; cover=${cover%/*}/cover.png;;
 esac
done
test -n "$cover" || exit 2
/bin/cp "$FIXTURE/fixture.png" "$cover"
echo "$cover" > "$FIXTURE/path"
echo 'meta:{"height":720}'
echo 'progress:45%'
echo "file:$FIXTURE/fixture.png"`)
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
		stubTool(t, `echo 'cover:NA'
printf 'cover:"%s"\n' "$STAGED_ART"
echo 'progress:12%'`)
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
