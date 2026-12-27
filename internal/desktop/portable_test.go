package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/karyeet/ytdlp-gui/internal/tools"
	"github.com/karyeet/ytdlp-gui/internal/validate"
)

func portableTestEnv(t *testing.T) {
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "TMP", "TEMP", "TMPDIR"} {
		t.Setenv(key, os.Getenv(key))
	}
	old, exe := portableRoot, applicationPath
	t.Cleanup(func() { portableRoot, applicationPath = old, exe })
}

func TestPortableStorage(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	external := t.TempDir()
	portableTestEnv(t)
	app := filepath.Join(base, "Portable copy")
	if err := os.Mkdir(app, 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(app, "ytdlp-gui"+tools.ExecutableSuffix)
	previous, _ := os.UserConfigDir()
	if dir, err := setupPortable(exe); err != nil || dir != "" {
		t.Fatal("installed copy entered portable mode")
	}
	if config, _ := os.UserConfigDir(); config != previous {
		t.Fatal("installed profile changed")
	}
	if err := os.WriteFile(filepath.Join(app, "portable.flag"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	root, err := setupPortable(exe)
	if err != nil || root != app {
		t.Fatal("portable mode", root, err)
	}
	portableRoot = root
	config, _ := os.UserConfigDir()
	cache, _ := os.UserCacheDir()
	data := filepath.Join(app, "data")
	for _, dir := range []string{config, cache, os.TempDir()} {
		if !validate.Inside(data, dir) {
			t.Fatalf("data escaped the portable folder: %s", dir)
		}
	}
	w := desktop(t)
	if w.folder != filepath.Join(root, "Downloads") {
		t.Fatal(w.folder)
	}
	w.store, err = openQueue(config, cache)
	if err != nil {
		t.Fatal(err)
	}
	if !validate.Inside(data, w.store.path) || !validate.Inside(data, w.store.partials) {
		t.Fatal("queue outside portable folder")
	}
	w.saveFolder(filepath.Join(root, "Movies"))
	if path := w.app.Preferences().String("folder"); path != "Movies" {
		t.Fatal("absolute portable preference", path)
	}
	d := download{Link: "https://example.org", Folder: w.folder, Media: "Video", Quality: "Best", Format: "MP4"}
	w.jobs = queue{{id: newID(), download: d, state: completed, file: filepath.Join(w.folder, "test.mp4")}, {id: newID(), download: d, state: paused}}
	w.jobs[1].Folder = external
	w.saveQueue()
	w.store.lock.Close()
	moved := filepath.Join(base, "Moved")
	if err := os.Rename(app, moved); err != nil {
		t.Fatal(err)
	}
	portableRoot, err = setupPortable(filepath.Join(moved, filepath.Base(exe)))
	if err != nil {
		t.Fatal(err)
	}
	config, _ = os.UserConfigDir()
	cache, _ = os.UserCacheDir()
	w.store, err = openQueue(config, cache)
	if err != nil {
		t.Fatal(err)
	}
	defer w.store.lock.Close()
	w.toolbar()
	jobs, _, err := w.store.load()
	if err != nil || len(jobs) != 2 || jobs[0].file != filepath.Join(moved, "Movies", "test.mp4") || jobs[0].Folder != w.folder || jobs[1].Folder != external {
		t.Fatal("lost destination after moving", err)
	}
	if restorePath("../outside") != "../outside" || restorePath("") != "" {
		t.Fatal("unsafe or empty relative path")
	}
}

func portableFolderTest(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "ytdlp-gui-windows-amd64 (2)")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "portable.flag"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	portableTestEnv(t)
	portableRoot, err = setupPortable(filepath.Join(root, "ytdlp-gui"+tools.ExecutableSuffix))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestPortableFolderButtons(t *testing.T) {
	root := portableFolderTest(t)
	w := desktop(t)
	defaultFolder := filepath.Join(root, "Downloads")
	savedFolder := filepath.Join(root, "Música & 50% #1 (日)")
	var opened []string
	watchFolderOpen(t, w, func(path string) error { opened = append(opened, path); return nil })
	test.Tap(button(t, w.win.Content(), theme.FolderOpenIcon().Name()))
	w.jobs = queue{{state: completed, download: download{Folder: savedFolder}}}
	w.refresh()
	test.Tap(button(t, w.list, theme.FolderOpenIcon().Name()))
	if !slices.Equal(opened, []string{defaultFolder, savedFolder}) {
		t.Fatalf("opened %q", opened)
	}
	if config, err := os.UserConfigDir(); err != nil || !validate.Inside(filepath.Join(root, "data"), config) {
		t.Fatal("opening a folder displaced portable settings", config, err)
	}
}

func TestPortableStorageBlocked(t *testing.T) {
	root := t.TempDir()
	portableTestEnv(t)
	for _, name := range []string{"portable.flag", "data"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	applicationPath = filepath.Join(root, "app")
	a := test.NewApp()
	defer a.Quit()
	newApplication := func(id string) fyne.App {
		if id != "" {
			t.Fatal("opened installed profile")
		}
		return a
	}
	Run(newApplication, "dev", repository, packagedHashes)
}
