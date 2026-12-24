package tools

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
	"sync"
	"time"

	"github.com/karyeet/ytdlp-gui/internal/localfs"
	"github.com/karyeet/ytdlp-gui/internal/validate"
)

func withUpdates(ctx context.Context, tools Paths, folder string) (Paths, error) {
	root, _ := os.UserCacheDir()
	cache := filepath.Join(root, "ytdlp-gui", "updates")
	if validate.Inside(cache, folder) {
		return Paths{}, errors.New("Choose a destination outside the update cache.")
	}
	updateMu.Lock()
	defer updateMu.Unlock()
	tools.YTDLP = updates.selectTool(ctx, cache, tools.YTDLP)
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
	if !validate.LocalPath(cache) {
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
			path := filepath.Join(cache, sum+DownloaderSuffix)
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
	dest := filepath.Join(cache, sum+DownloaderSuffix)
	metadata, _ := json.Marshal(m)
	if !localfs.ReplaceFile(dest, data, 0700) || !matches(dest, sum) || !localfs.ReplaceFile(manifest, metadata, 0600) {
		return chosen
	}
	if chosen != starter && chosen != dest {
		_ = os.Remove(chosen)
	}
	return dest
}
