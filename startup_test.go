package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func TestStartup(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(name, root)
	}
	a := test.NewApp()
	defer a.Quit()
	a.Preferences().SetString("folder", "relative")
	before := len(a.Driver().AllWindows())
	run(a)
	wins := a.Driver().AllWindows()
	if len(wins) != before+1 {
		t.Fatal("expected one additional app window")
	}
	for _, win := range wins {
		if win.Title() == "yt-dlp GUI" {
			defer win.Close()
			if _, ok := win.Canvas().Focused().(*widget.Entry); !ok {
				t.Fatal("the URL field should have keyboard focus")
			}
			if a.Settings().Theme().Color(theme.ColorNamePrimary, theme.VariantDark) == nil {
				t.Fatal("missing dark theme accent")
			}
			return
		}
	}
	t.Fatal("expected the main window")
}

func TestDestinationValidation(t *testing.T) {
	w := desktop(t)
	w.app.Preferences().SetString("folder", "../untrusted")
	w.toolbar()
	if !filepath.IsAbs(w.folder) || filepath.Base(w.folder) != "Downloads" {
		t.Fatal("used an invalid saved destination")
	}
	name := filepath.Join(t.TempDir(), "Recordings & mixes #1")
	if err := os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := storage.ListerForURI(storage.NewFileURI(name))
	if err != nil {
		t.Fatal(err)
	}
	w.selectFolder(dir, nil)
	if w.folder != name || w.app.Preferences().String("folder") != name {
		t.Fatal("valid destination not saved")
	}
	w.selectFolder(nil, nil)
	w.selectFolder(nil, errors.New("permission denied"))
	if w.folder != name || w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("picker error or cancel changed the destination")
	}
}

func TestRejectUnsafeOpen(t *testing.T) {
	w := desktop(t)
	w.openFolder("not-an-absolute-folder")
	if w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("unsafe folder must not be opened")
	}
}

func TestDisplayLimit(t *testing.T) {
	s := displayText(strings.Repeat("演奏", 2048))
	if len(s) > 1030 || !strings.HasSuffix(s, "…") {
		t.Fatal("long display strings should be clipped")
	}
}

func TestReverseAndClear(t *testing.T) {
	w := desktop(t)
	w.jobs = queue{{state: active}}
	w.refresh()
	root := w.win.Content()
	test.Tap(button(t, root, theme.MoveDownIcon().Name()))
	w.add("https://example.org/watch")
	if len(w.visible) != 2 || w.visible[0] != w.jobs[1] {
		t.Fatal("new item should be first in reversed order")
	}
	test.Tap(button(t, root, theme.MoveUpIcon().Name()))
	if w.visible[0] != w.jobs[0] {
		t.Fatal("failed to restore queued order")
	}
}

func TestNoArtworkOnInvalidDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cover.png")
	if loadCover(path) != nil {
		t.Fatal("nonexistent directory")
	}
	if err := os.WriteFile(filepath.Join(dir, "unrelated.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if loadCover(dir) != nil || decodeCover(dir) != nil {
		t.Fatal("non-file loaded as cover")
	}
}
func TestWaitingClose(t *testing.T) {
	w := desktop(t)
	w.jobs = queue{{state: waiting}}
	w.close()
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), theme.ConfirmIcon().Name()))
	if !w.closing {
		t.Fatal("did not close a waiting queue")
	}
}
