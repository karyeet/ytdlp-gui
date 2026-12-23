//go:build linux || windows

// The installers run this as the uninstalling user. Never accept a path from
// the installer, the saved download preferences or the remote update manifest.
package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

const appID = "com.github.karyeet.ytdlp-gui"

var (
	asset = regexp.MustCompile(`^[0-9a-f]{64}` + regexp.QuoteMeta(assetSuffix) + "$")
	job   = regexp.MustCompile("^[0-9a-f]{32}$")
	stage = regexp.MustCompile(`^\.stage-[0-9]+$`)
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "--uninstall" {
		return
	}
	config := configDir()
	cache, _ := os.UserCacheDir()
	clean(config, "fyne", func(dir *os.Root) {
		prune(dir, appID, removeFile("preferences.json"))
	})
	settings, _ := os.UserConfigDir()
	clean(settings, "ytdlp-gui", func(dir *os.Root) {
		removeFile("queue.json")(dir)
		removeFile("queue.lock")(dir)
	})
	clean(cache, "fyne", func(dir *os.Root) {
		prune(dir, appID, removeFile("icon.png"))
	})
	clean(cache, "ytdlp-gui", func(dir *os.Root) {
		prune(dir, "updates", cleanUpdates)
		prune(dir, "partials", func(partials *os.Root) {
			entries, _ := fs.ReadDir(partials.FS(), ".")
			for _, entry := range entries {
				if entry.IsDir() && job.MatchString(entry.Name()) {
					_ = partials.RemoveAll(entry.Name())
				}
			}
		})
	})
}

func clean(base, name string, visit func(*os.Root)) {
	info, err := os.Lstat(base)
	if !filepath.IsAbs(base) || err != nil || !info.IsDir() {
		return
	}
	root, err := os.OpenRoot(base)
	if err == nil {
		defer root.Close()
		prune(root, name, visit)
	}
}

// Never follow a link into another application's directory. Removing a single
// directory succeeds only if it is empty, preserving any unrelated contents.
func prune(parent *os.Root, name string, visit func(*os.Root)) {
	if info, err := parent.Lstat(name); err != nil || !info.IsDir() {
		return
	}
	if dir, err := parent.OpenRoot(name); err == nil {
		visit(dir)
		dir.Close()
		_ = parent.Remove(name)
	}
}

func removeFile(name string) func(*os.Root) {
	return func(dir *os.Root) {
		if info, err := dir.Lstat(name); err == nil && info.Mode().IsRegular() {
			_ = dir.Remove(name)
		}
	}
}

func cleanUpdates(dir *os.Root) {
	entries, _ := fs.ReadDir(dir.FS(), ".")
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case name == "current.json" || asset.MatchString(name):
			removeFile(name)(dir)
		case stage.MatchString(name):
			prune(dir, name, removeFile("file"))
		}
	}
}
