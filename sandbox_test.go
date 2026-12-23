package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadBoundary(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "unrelated.txt")
	if err := os.WriteFile(secret, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SAVE", dir)
	t.Setenv("PRIVATE_CANARY", "should-never-be-inherited")
	stubTool(t, "boundary")
	d := download{"https://example.org/video", dir, "Video", "Best", "MP4", ""}
	var j item
	if err := d.run(t.Context(), j.update); err != nil {
		t.Fatal(err)
	}
	if j.file != filepath.Join(dir, "song.mp4") {
		t.Fatalf("missing final file: %v", j)
	}
	if _, err := os.Stat(j.title); !os.IsNotExist(err) {
		t.Fatal("leftover sandbox")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatal("unexpected destination entries")
	}
}

func TestInvalidOrFailedDownloadsNeverPublish(t *testing.T) {
	for _, mode := range []string{"badext", "missing", "partial", "duplicate", "nosave", "overwrite"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			stubTool(t, mode)
			t.Setenv("SAVE", dir)
			d := download{"https://example.org/video", dir, "Video", "Best", "MP4", ""}
			path := filepath.Join(dir, "song.mp4")
			if mode == "overwrite" {
				if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var j item
			if err := d.run(t.Context(), j.update); err == nil || errors.Is(err, context.Canceled) || j.file != "" {
				t.Fatal("untrusted output marked saved", err, j.file)
			}
			data, err := os.ReadFile(path)
			if mode == "overwrite" {
				if err != nil || string(data) != "original" {
					t.Fatal("overwrote destination")
				}
			} else if !os.IsNotExist(err) {
				t.Fatal("saved partial file")
			}
		})
	}
}
func TestScratchAndPublishFailures(t *testing.T) {
	base := t.TempDir()
	out := t.TempDir()
	path := filepath.Join(base, "video.mp4")
	if err := os.WriteFile(path, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := publishMedia(base, out, filepath.Join(out, "video.mp4")); err == nil {
		t.Fatal("outside path accepted")
	}
	if _, err := publishMedia(base, out, base+string(os.PathSeparator)+".."+string(os.PathSeparator)+"video.mp4"); err == nil {
		t.Fatal("escape")
	}
	if _, err := publishMedia(base, out, filepath.Join(base, "bad.cmd")); err == nil {
		t.Fatal("executable file allowed")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := copyMedia(out, path+".gone", info); err == nil {
		t.Fatal("missing input copied")
	}
	other := filepath.Join(base, "other.mp4")
	if err := os.WriteFile(other, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := copyMedia(out, other, info); err == nil {
		t.Fatal("changed input copied")
	}
	if err := os.Truncate(path, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := copyMedia(out, path, info); err == nil {
		t.Fatal("short read accepted")
	}
	if _, err := os.Stat(filepath.Join(out, "video.mp4")); !os.IsNotExist(err) {
		t.Fatal("partial output left behind")
	}
	stubTool(t, "save")
	d := download{"https://example.org", "relative", "Video", "Best", "MP4", ""}
	if err := d.run(t.Context(), nil); err == nil {
		t.Fatal("relative folder allowed")
	}
	d.folder = out
	if err := d.runIn(t.Context(), toolset{}, filepath.Join(base, "missing"), nil); err == nil {
		t.Fatal("invalid scratch accepted")
	}
	if err := d.runIn(t.Context(), toolset{}, t.TempDir(), nil); err == nil {
		t.Fatal("missing tool accepted")
	}
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(k, path)
	}
	if err := d.run(t.Context(), nil); err == nil {
		t.Fatal("ran without scratch")
	}
}

func TestCannotExecuteDownloadedProgram(t *testing.T) {
	stubTool(t, "execfile")
	d := download{"https://example.org", t.TempDir(), "Video", "Best", "MP4", ""}
	if err := d.run(t.Context(), func(progress) {}); err != nil {
		t.Fatal(err)
	}
}

func TestScratchAlias(t *testing.T) {
	parent := t.TempDir()
	real := t.TempDir()
	alias := filepath.Join(parent, "temp")
	if err := os.Symlink(real, alias); err != nil {
		t.Skip("directory symlinks unavailable")
	}
	out := t.TempDir()
	stubTool(t, "save")
	for _, key := range []string{"TMPDIR", "TEMP", "TMP"} {
		t.Setenv(key, alias)
	}
	d := download{"https://example.org/test", out, "Video", "Best", "MP4", ""}
	if err := d.run(t.Context(), func(progress) {}); err != nil {
		t.Fatal(err)
	}
}

func TestMissingScratchParent(t *testing.T) {
	out := t.TempDir()
	stubTool(t, "save")
	for _, key := range []string{"TMPDIR", "TEMP", "TMP"} {
		t.Setenv(key, filepath.Join(out, "gone"))
	}
	d := download{"https://example.org/test", out, "Video", "Best", "MP4", ""}
	if err := d.run(t.Context(), nil); err == nil {
		t.Fatal("missing temporary root")
	}
}
