package main

import (
	"bytes"
	"errors"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

type remoteFolder struct{ fyne.ListableURI }

func (remoteFolder) Scheme() string { return "https" }
func (remoteFolder) Path() string   { return "/downloads" }

type failingOpener struct{ fyne.App }

func (failingOpener) OpenURL(*url.URL) error { return errors.New("no folder handler") }

func TestFolderInteractions(t *testing.T) {
	t.Run("choose", func(t *testing.T) {
		w := desktop(t)
		w.folder = t.TempDir()
		test.Tap(w.folderButton)
		if w.win.Canvas().Overlays().Top() == nil {
			t.Fatal("folder picker not shown")
		}
	})
	t.Run("reject remote", func(t *testing.T) {
		w := desktop(t)
		previous := w.folder
		w.selectFolder(remoteFolder{}, nil)
		if w.folder != previous || w.win.Canvas().Overlays().Top() == nil {
			t.Fatal("accepted a non-file destination")
		}
	})
	t.Run("no handler", func(t *testing.T) {
		w := desktop(t)
		w.app = failingOpener{w.app}
		w.openFolder(t.TempDir())
		if w.win.Canvas().Overlays().Top() == nil {
			t.Fatal("folder open failed silently")
		}
	})
}

func TestMainEntryPoint(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(name, root)
	}
	openTestQueue(t, root)
	a := test.NewApp()
	defer a.Quit()
	saved := newApplication
	defer func() { newApplication = saved }()
	newApplication = func(id string) fyne.App {
		if id != "com.github.karyeet.ytdlp-gui" {
			t.Errorf("wrong preferences ID: %q", id)
		}
		return a
	}
	before := len(a.Driver().AllWindows())
	main()
	if len(a.Driver().AllWindows()) != before+1 {
		t.Error("entry point did not open the download window")
	}
}

func TestUpdateNotification(t *testing.T) {
	w := desktop(t)
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"tag_name":"v2.0.0"}`))}, nil
	})}
	w.notifyUpdate(t.Context(), client, "v1.0.0")
	if !w.banner.Visible() {
		t.Fatal("newer stable release should appear")
	}
}

func TestInvalidRepository(t *testing.T) {
	original := repository
	defer func() { repository = original }()
	repository = "bad\nrepo"
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("malformed request sent")
		return nil, nil
	})}
	if tag := checkUpdate(t.Context(), client, "v1.0.0"); tag != "" {
		t.Fatal(tag)
	}
}

func TestCoverDisappeared(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cover.png")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if readCover(path, info) != nil {
		t.Fatal("vanished image was accepted")
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, sampleCover(1)); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if readCover(path, info) != nil {
		t.Fatal("replaced cover was accepted")
	}
}
func TestTruncatedCover(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, sampleCover(0)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cover.png")
	if err := os.WriteFile(path, buf.Bytes()[:buf.Len()/2], 0600); err != nil {
		t.Fatal(err)
	}
	if decodeCover(path) != nil {
		t.Fatal("accepted incomplete image")
	}
}
func TestCoverGrowingDuringDownload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cover.png")
	var data bytes.Buffer
	if err := png.Encode(&data, sampleCover(0)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	// The old prefix is a complete PNG. A successful decode alone does not
	// establish that the file still matches the inspected metadata.
	if err := os.WriteFile(path, append(data.Bytes(), 1), 0600); err != nil {
		t.Fatal(err)
	}
	if readCover(path, before) != nil {
		t.Fatal("decoded a thumbnail that was still being written")
	}
}
