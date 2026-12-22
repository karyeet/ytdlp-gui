package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Release builds inject the version and repository with -ldflags.
var version = "dev"
var repository = "karyeet/ytdlp-gui"

func stableVersion(tag string) ([3]uint64, bool) {
	var parts [3]uint64
	fields := strings.Split(strings.TrimPrefix(tag, "v"), ".")
	if len(fields) != len(parts) || !strings.HasPrefix(tag, "v") {
		return parts, false
	}
	for i, field := range fields {
		n, err := strconv.ParseUint(field, 10, 64)
		if err != nil || strconv.FormatUint(n, 10) != field {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

func newerRelease(current, latest string) bool {
	a, validCurrent := stableVersion(current)
	b, validLatest := stableVersion(latest)
	if !validCurrent || !validLatest {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return b[i] > a[i]
		}
	}
	return false
}

func releaseURL(tag string) string {
	return "https://github.com/" + repository + "/releases/tag/" + tag
}

// An unavailable update service should never interrupt downloads.
func checkUpdate(ctx context.Context, client *http.Client, current string) string {
	if _, ok := stableVersion(current); !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	endpoint := "https://api.github.com/repos/" + repository + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ytdlp-gui/"+current)
	// The update request should never leave the configured GitHub endpoint.
	direct := &http.Client{Transport: client.Transport, Timeout: client.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := direct.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	const maxBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(body) > maxBody || json.Unmarshal(body, &release) != nil ||
		release.Draft || release.Prerelease || !newerRelease(current, release.Tag) {
		return ""
	}
	return release.Tag
}
