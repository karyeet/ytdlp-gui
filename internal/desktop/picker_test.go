package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

type pickerWindow struct{ fyne.Window }

func (pickerWindow) RunNative(fn func(any)) { fn("test window") }

func TestNativeFolderChoice(t *testing.T) {
	next := filepath.Join(t.TempDir(), "A+B & 50% #1")
	if err := os.Mkdir(next, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(next, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		err        error
		fallback   bool
	}{
		{"select", next, nil, false},
		{"cancel", "", nil, false},
		{"unavailable", "", errors.New("picker unavailable"), true},
		{"error with result", next, errors.New("picker failed"), true},
		{"unsafe", "../relative", nil, true},
		{"not a folder", file, nil, true},
		{"gone", filepath.Join(next, "gone"), nil, true},
		{"close while picking", next, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := desktop(t)
			start := t.TempDir()
			w.folder = start
			w.app.Preferences().SetString("folder", start)
			w.win = pickerWindow{w.win}
			callbacks := make(chan func(), 2)
			fyne.SetCurrentApp(queuedApp{w.app, queuedDriver{w.app.Driver(), callbacks}})
			defer fyne.SetCurrentApp(w.app)
			old := pickNativeFolder
			t.Cleanup(func() { pickNativeFolder = old })
			pickNativeFolder = func(owner any, current string) (string, error) {
				if owner != "test window" || current != start {
					t.Error("picker missing parent or start folder")
				}
				return tc.path, tc.err
			}
			test.Tap(w.folderButton)
			if !w.folderButton.Disabled() {
				t.Fatal("picker can open twice")
			}
			if tc.name == "close while picking" {
				w.close()
			}
			select {
			case f := <-callbacks:
				f()
			case <-time.After(5 * time.Second):
				t.Fatal("picker did not finish")
			}
			if tc.name != "close while picking" && w.folderButton.Disabled() {
				t.Fatal("selector still disabled")
			}
			if (w.win.Canvas().Overlays().Top() != nil) != tc.fallback {
				t.Fatal("unexpected fallback state")
			}
			want := start
			if tc.name == "select" {
				want = next
				if w.folderButton.Text != filepath.Base(next) {
					t.Fatal("label unchanged")
				}
			}
			if w.folder != want || w.app.Preferences().String("folder") != want {
				t.Fatal("wrong selection", w.folder)
			}
		})
	}
}
