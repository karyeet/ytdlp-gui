//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestStarterSignature(t *testing.T) {
	root := os.Getenv("BUNDLE")
	sums, err := os.ReadFile(filepath.Join(root, "SHA2-256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := os.ReadFile(filepath.Join(root, "SHA2-256SUMS.sig"))
	if err != nil {
		t.Fatal(err)
	}
	hash, stamp := (signedList{sums, signature}).verify(releaseKey(), assetName())
	if stamp != starterTime || !matches(filepath.Join(root, "tools", "yt-dlp"+executableSuffix), hash) {
		t.Fatal("starter mismatch", stamp, hash)
	}
}

// Exercise the package with no network beyond the loopback media fixture.
func TestLocalDownload(t *testing.T) {
	previous, old, oldUpdates := bundleDir, packagedHashes, updates
	t.Cleanup(func() { bundleDir, packagedHashes, updates = previous, old, oldUpdates })
	bundleDir = filepath.Join(os.Getenv("BUNDLE"), "tools")
	packagedHashes = os.Getenv("BUNDLE_HASHES")
	updates.checked = true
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

		gotTitle = gotTitle || p.title != "" && p.file == ""
		gotProgress = gotProgress || p.status != ""
		if p.file != "" {
			file = p.file
		}
	})
	if err != nil {
		t.Fatal("local fixture download failed", err)
	}
	if !gotHeight || !gotCover || !gotTitle || !gotProgress || filepath.Dir(file) != d.folder {
		t.Fatal("missing download metadata")
	}
	data, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(data, payload) {
		t.Fatalf("downloaded bytes differ: %v", err)
	}
}

func TestSandboxAudio(t *testing.T) {
	root := os.Getenv("BUNDLE")
	tools := filepath.Join(root, "tools")
	// One second of silent mono PCM, no external media or network required.
	var data bytes.Buffer
	data.WriteString("RIFF")
	put := func(v any) {
		if err := binary.Write(&data, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	put(uint32(36 + 88200))
	data.WriteString("WAVEfmt ")
	put(uint32(16))
	put(uint16(1))
	put(uint16(1))
	put(uint32(44100))
	put(uint32(88200))
	put(uint16(2))
	put(uint16(16))
	data.WriteString("data")
	put(uint32(88200))
	data.Write(make([]byte, 88200))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		http.ServeContent(w, r, "source.wav", time.Time{}, bytes.NewReader(data.Bytes()))
	}))
	defer server.Close()
	previous, old, oldUpdates := bundleDir, packagedHashes, updates
	t.Cleanup(func() { bundleDir, packagedHashes, updates = previous, old, oldUpdates })
	bundleDir, packagedHashes, updates.checked = tools, os.Getenv("BUNDLE_HASHES"), true
	d := download{server.URL + "/source.wav", t.TempDir(), "Audio", "Best", "MP3"}
	var j item
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := d.run(ctx, j.update); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(j.file)
	if err != nil || filepath.Ext(j.file) != ".mp3" || len(out) < 1000 || !bytes.HasPrefix(out, []byte("ID3")) {
		t.Fatal("invalid MP3 output", err, len(out))
	}
}

// Run each bundled executable through the same launcher as a download.
// Only fixed version queries are logged, never user URLs or traffic.
func TestSandboxStartup(t *testing.T) {
	dir := filepath.Join(os.Getenv("BUNDLE"), "tools")
	tools, err := verifyBundle(dir, t.TempDir(), os.Getenv("BUNDLE_HASHES"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"yt-dlp", "deno", "ffmpeg", "ffprobe"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			work := filepath.Join(base, "work")
			if err := os.Mkdir(work, 0700); err != nil {
				t.Fatal(err)
			}
			staged, err := stageTools(tools, base)
			if err != nil {
				t.Fatal(err)
			}
			bin := filepath.Dir(staged.deno)
			flag := "--version"
			if name == "ffmpeg" || name == "ffprobe" {
				flag = "-version"
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(bin, name+executableSuffix), flag)
			cmd.Dir = work
			cmd.Env = cleanEnvironment(bin, work)
			var diag diagnostics
			cmd.Stderr = &diag
			pipe, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer pipe.Close()
			wait, err := startTool(ctx, cmd)
			if err != nil {
				t.Fatal(err)
			}
			n, _ := io.Copy(io.Discard, pipe)
			if err := wait(); err != nil || n == 0 {
				t.Fatalf("sandbox startup: %v: %s", err, displayText(string(diag.tail)))
			}
		})
	}
}
