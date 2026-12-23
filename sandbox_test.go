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
	d := download{"https://example.org/video", dir, "Video", "Best", "Auto"}
	var j item
	if err := d.run(t.Context(), j.update); err != nil {
		t.Fatal(err)
	}
	if j.file != filepath.Join(dir, "song.webm") {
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
			d := download{"https://example.org/video", dir, "Video", "Best", "Auto"}
			path := filepath.Join(dir, "song.webm")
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
