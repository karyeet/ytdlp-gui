package main

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Injected at packaging time in the order yt-dlp, Deno, FFmpeg, ffprobe.
var packagedHashes string
var prepareTools = bundledTools
var applicationPath, _ = os.Executable()
var bundleDir = filepath.Join(filepath.Dir(applicationPath), "tools")

type toolset struct{ ytdlp, deno, ffmpeg string }

func matches(path, digest string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 512<<20 {
		return false
	}
	return matchesRegular(path, info, digest)
}

func matchesRegular(path string, info os.FileInfo, digest string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	cur, err := f.Stat()
	hash := sha256.New()
	n, copyErr := io.Copy(hash, io.LimitReader(f, info.Size()+1))
	return err == nil && os.SameFile(info, cur) && copyErr == nil && n == info.Size() && hex.EncodeToString(hash.Sum(nil)) == digest
}

func inside(dir, folder string) bool {
	rel, err := filepath.Rel(dir, folder)
	return err == nil && filepath.IsLocal(rel)
}

func bundledName(name string) string {
	if name == "yt-dlp" {
		return name + downloaderSuffix
	}
	return name + executableSuffix
}
func verifyBundle(dir, folder, hashes string) (toolset, error) {
	sums := strings.Split(hashes, ",")
	info, err := os.Lstat(dir)
	if len(sums) != 4 || err != nil || !info.IsDir() || !localPath(dir) {
		return toolset{}, errors.New("Verified tool bundle missing. Extract the complete application archive.")
	}
	if inside(dir, folder) {
		return toolset{}, errors.New("Choose a destination outside the tools directory.")
	}
	var paths [4]string
	for i, name := range []string{"yt-dlp", "deno", "ffmpeg", "ffprobe"} {
		paths[i] = filepath.Join(dir, bundledName(name))
		if !matches(paths[i], sums[i]) {
			return toolset{}, errors.New(name + " failed verification. Extract a fresh application archive.")
		}
	}
	return toolset{paths[0], paths[1], paths[2]}, nil
}

func bundledTools(ctx context.Context, folder string) (toolset, error) {
	tools, err := verifyBundle(bundleDir, folder, packagedHashes)
	if err != nil {
		return toolset{}, err
	}
	return withUpdates(ctx, tools, folder)
}

func withUpdates(ctx context.Context, tools toolset, folder string) (toolset, error) {
	root, _ := os.UserCacheDir()
	cache := filepath.Join(root, "ytdlp-gui", "updates")
	if inside(cache, folder) {
		return toolset{}, errors.New("Choose a destination outside the update cache.")
	}
	updateMu.Lock()
	defer updateMu.Unlock()
	tools.ytdlp = updates.selectTool(ctx, cache, tools.ytdlp)
	return tools, nil
}

// Serialize signed update selection, including changes to the shared cache.
var updateMu sync.Mutex

type updater struct {
	key     *rsa.PublicKey
	client  *http.Client
	checked bool
}

var updates = updater{key: releaseKey(), client: &http.Client{CheckRedirect: allowToolRedirect}}

func assetName() string {
	return map[string]string{"windows": "yt-dlp_win.zip", "linux": "yt-dlp_linux", "darwin": "yt-dlp_macos"}[runtime.GOOS]
}

func allowToolRedirect(req *http.Request, via []*http.Request) error {
	u := req.URL
	if len(via) > 5 || u.Scheme != "https" || u.User != nil || (u.Host != "github.com" && u.Host != "release-assets.githubusercontent.com") {
		return http.ErrUseLastResponse
	}
	return nil
}

func fetchTool(ctx context.Context, client *http.Client, name string, limit int64) []byte {
	// Only fixed asset names from this file are used.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://github.com/yt-dlp/yt-dlp/releases/latest/download/"+name, nil)
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || res.StatusCode != http.StatusOK || int64(len(b)) > limit {
		return nil
	}
	return b
}

func (u *updater) selectTool(ctx context.Context, cache, starter string) string {
	if !localPath(cache) {
		return starter
	}
	_ = os.MkdirAll(cache, 0700)
	info, err := os.Lstat(cache)
	if err != nil || !info.IsDir() {
		return starter
	}
	asset := assetName()
	manifest := filepath.Join(cache, "current.json")
	chosen, stamp := starter, starterTime
	if info, err := os.Lstat(manifest); err == nil && info.Mode().IsRegular() && info.Size() <= 128<<10 {
		var m signedList
		b, _ := os.ReadFile(manifest)
		if json.Unmarshal(b, &m) == nil {
			sum, created := m.verify(u.key, asset)
			path := filepath.Join(cache, sum+downloaderSuffix)
			if created > stamp && matches(path, sum) {
				chosen, stamp = path, created
			}
		}
	}
	if u.checked {
		return chosen
	}
	u.checked = true
	check, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	m := signedList{fetchTool(check, u.client, "SHA2-256SUMS", 64<<10), fetchTool(check, u.client, "SHA2-256SUMS.sig", 1024)}
	sum, created := m.verify(u.key, asset)
	if sum == "" || created <= stamp {
		return chosen
	}
	download, stop := context.WithTimeout(ctx, 90*time.Second)
	defer stop()
	data := fetchTool(download, u.client, asset, 96<<20)
	digest := sha256.Sum256(data)
	if len(data) == 0 || hex.EncodeToString(digest[:]) != sum {
		return chosen
	}
	dest := filepath.Join(cache, sum+downloaderSuffix)
	metadata, _ := json.Marshal(m)
	if !replaceFile(dest, data, 0700) || !matches(dest, sum) || !replaceFile(manifest, metadata, 0600) {
		return chosen
	}
	if chosen != starter && chosen != dest {
		_ = os.Remove(chosen)
	}
	return dest
}

func replaceFile(path string, data []byte, mode os.FileMode) bool {
	dir, err := os.MkdirTemp(filepath.Dir(path), ".stage-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "file")
	return os.WriteFile(tmp, data, mode) == nil && os.Rename(tmp, path) == nil
}
