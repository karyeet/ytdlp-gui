package desktop

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

func TestLightSurfaceContrast(t *testing.T) {
	w := desktop(t)
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, w.app.Settings().ThemeVariant()} {
		bg := w.app.Settings().Theme().Color(theme.ColorNameInputBackground, variant)
		text := w.app.Settings().Theme().Color(theme.ColorNameDisabled, variant)
		if color.GrayModel.Convert(bg).(color.Gray).Y < 245 || color.GrayModel.Convert(text).(color.Gray).Y > 116 {
			t.Errorf("metadata needs dark text on a white surface, got %v on %v", text, bg)
		}
	}
}

func TestCloseConfirmation(t *testing.T) {
	w := desktop(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w.jobs = queue{{state: active, cancel: cancel}}
	w.close()
	popup := w.win.Canvas().Overlays().Top()
	test.Tap(button(t, popup, theme.CancelIcon().Name()))
	if ctx.Err() != nil || w.closing {
		t.Fatal("cancelled without confirmation")
	}
	w.close()
	popup = w.win.Canvas().Overlays().Top()
	test.Tap(button(t, popup, theme.ConfirmIcon().Name()))
	if ctx.Err() == nil || !w.closing {
		t.Fatal("download still active after confirmation")
	}
	w.close()
	w.jobs = nil
	w.close()
}

func TestFolderAndHome(t *testing.T) {
	w := desktop(t)
	dir := t.TempDir()
	w.folder = filepath.Join(dir, "Downloads")
	var opened string
	watchFolderOpen(t, w, func(path string) error { opened = path; return nil })
	test.Tap(button(t, w.win.Content(), theme.FolderOpenIcon().Name()))
	if opened != w.folder {
		t.Fatalf("opened %q, want %q", opened, w.folder)
	}
	if _, err := os.Stat(w.folder); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "blocked")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	w.openFolder(path)
	if w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("folder creation failure should be visible")
	}
	test.Tap(button(t, w.win.Content(), "Video"))
	test.Tap(button(t, w.win.Content(), theme.HomeIcon().Name()))
	if w.filter != "All" {
		t.Fatal("home should show all downloads")
	}
}

func TestRetryForgetsStaleDetails(t *testing.T) {
	w := desktop(t)
	w.jobs = queue{{state: active}, {state: failed, file: "old.mp4", bytes: 4000, title: "old", download: download{Link: "https://example.org/new"}}}
	w.refresh()
	r := newRow().(*row)
	w.list.UpdateItem(1, r)
	test.Tap(r.action)
	if w.jobs[1].file != "" || w.jobs[1].bytes != 0 {
		t.Fatal("retry kept stale output details")
	}
}
