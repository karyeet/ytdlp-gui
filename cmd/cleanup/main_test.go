//go:build linux || windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const id = "com.github.karyeet.ytdlp-gui"

func profile(t *testing.T) (string, string, string) {
	t.Helper()
	original := os.Args
	t.Cleanup(func() { os.Args = original })
	os.Args = []string{"cleanup", "--uninstall"}
	home := t.TempDir()
	config := filepath.Join(home, ".config")
	cache := filepath.Join(home, ".cache")
	if runtime.GOOS == "windows" {
		config = filepath.Join(home, "AppData", "Roaming")
		cache = filepath.Join(home, "AppData", "Local")
	}
	for name, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "APPDATA": config, "LOCALAPPDATA": cache,
		"XDG_CONFIG_HOME": config, "XDG_CACHE_HOME": cache,
	} {
		t.Setenv(name, value)
	}
	return home, config, cache
}

func put(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestUninstall(t *testing.T) {
	home, config, cache := profile(t)
	updates := filepath.Join(cache, "ytdlp-gui", "updates")
	asset := strings.Repeat("1a", 32)
	if runtime.GOOS == "windows" {
		asset += ".zip"
	}
	put(t, filepath.Join(config, "fyne", id, "preferences.json"))
	put(t, filepath.Join(cache, "fyne", id, "icon.png"))
	put(t, filepath.Join(config, "ytdlp-gui", "queue.json"))
	put(t, filepath.Join(config, "ytdlp-gui", "queue.lock"))
	put(t, filepath.Join(cache, "ytdlp-gui", "partials", strings.Repeat("a", 32), "song.mp4.part"))
	put(t, filepath.Join(updates, "current.json"))
	put(t, filepath.Join(updates, asset))
	put(t, filepath.Join(updates, ".stage-12345", "file"))
	download := filepath.Join(home, "Downloads", "movie.mp4")
	put(t, download)
	os.Args[1] = "--help"
	main()
	if _, err := os.Stat(filepath.Join(updates, asset)); err != nil {
		t.Fatal("removed cache without explicit uninstall request")
	}
	os.Args[1] = "--uninstall"
	main()
	main()
	for _, dir := range []string{filepath.Join(config, "ytdlp-gui"), filepath.Join(config, "fyne"), filepath.Join(cache, "fyne"), filepath.Join(cache, "ytdlp-gui")} {
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Errorf("left %s: %v", dir, err)
		}
	}
	if b, err := os.ReadFile(download); err != nil || string(b) != "keep" {
		t.Fatal("changed download")
	}
}

func TestPreserveUnownedFiles(t *testing.T) {
	_, config, cache := profile(t)
	updates := filepath.Join(cache, "ytdlp-gui", "updates")
	files := []string{
		filepath.Join(cache, "ytdlp-gui", "partials", "unrelated", "other.mp4"),
		filepath.Join(config, "fyne", "settings.json"),
		filepath.Join(config, "fyne", "other.app", "preferences.json"),
		filepath.Join(config, "fyne", id, "song.mp3"),
		filepath.Join(cache, "fyne", id, "video.mkv"),
		filepath.Join(updates, "other.zip"),
		filepath.Join(updates, strings.Repeat("z", 64)),
		filepath.Join(updates, ".stage-mine", "file"),
		filepath.Join(updates, ".stage-123", "unrelated"),
		filepath.Join(updates, ".stage-456"),
		filepath.Join(updates, "current.json", "unrelated"),
	}
	for _, path := range files {
		put(t, path)
	}
	main()
	for _, path := range files {
		if b, err := os.ReadFile(path); err != nil || string(b) != "keep" {
			t.Errorf("changed %s", path)
		}
	}
}

func TestNoLinkedDirectories(t *testing.T) {
	home, config, _ := profile(t)
	target := filepath.Join(home, "elsewhere")
	secret := filepath.Join(target, id, "preferences.json")
	put(t, secret)
	if err := os.MkdirAll(config, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(config, "fyne")); err != nil {
		t.Skip(err)
	}
	main()
	if b, err := os.ReadFile(secret); err != nil || string(b) != "keep" {
		t.Fatal("followed a link")
	}
}
