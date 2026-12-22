//go:build integration

package main

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Serve a small synthetic payload locally. No third-party site or FFmpeg is needed.
func TestLocalDownload(t *testing.T) {
	payload := bytes.Repeat([]byte("test video payload"), 4096)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/watch":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<html><head><title>Local test</title><meta property="og:image" content="http://%s/cover.png"></head><body><video poster="/cover.png"><source src="/sample.mp4" type="video/mp4" label="360p" data-res="360"></video></body></html>`, r.Host)
			return
		case "/cover.png":
			w.Header().Set("Content-Type", "image/png")
			png.Encode(w, sampleCover(1))
			return
		case "/sample.mp4":
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "sample.mp4", time.Time{}, bytes.NewReader(payload))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	d := download{server.URL + "/watch", t.TempDir(), "Video", "Best", "Auto"}
	var gotTitle, gotProgress, gotCover, gotHeight bool
	var file string
	err := d.run(ctx, func(p progress) {
		gotCover = gotCover || p.cover != nil
		gotHeight = gotHeight || p.meta.Height == 360
		if p.status != "" && !gotCover {
			t.Error("missing thumbnail during download")
		}
		t.Logf("title=%q status=%q meta=%+v cover=%t", p.title, p.status, p.meta, p.cover != nil)
		gotTitle = gotTitle || p.title != "" && p.file == ""
		gotProgress = gotProgress || p.status != ""
		if p.file != "" {
			file = p.file
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !gotHeight || !gotCover || !gotTitle || !gotProgress || filepath.Dir(file) != d.folder {
		t.Fatal("missing download metadata")
	}
	data, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(data, payload) {
		t.Fatalf("downloaded bytes differ: %v", err)
	}
}
