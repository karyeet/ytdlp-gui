package localfs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQueueStorage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "config")
	resolved, err := QueueDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(resolved, "queue.json")
	if !ReplaceFile(file, []byte("old"), 0600) || !ReplaceFile(file, []byte("new"), 0600) {
		t.Fatal("could not replace existing queue")
	}
	if content, err := os.ReadFile(file); err != nil || string(content) != "new" {
		t.Fatal(string(content), err)
	}
	if _, err := QueueDir(file); err == nil {
		t.Error("accepted file as directory")
	}
	if ReplaceFile(filepath.Join(file, "child"), nil, 0600) {
		t.Error("accepted invalid parent")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Error("left staging files", entries, err)
	}
}

func TestResumeDirectory(t *testing.T) {
	work := filepath.Join(t.TempDir(), "scratch")
	if err := PrepareWork(filepath.Join(work, "absent")); err == nil {
		t.Error("created missing parent")
	}
	if err := TrimWork(work); err == nil {
		t.Error("accepted missing directory")
	}
	if err := PrepareWork(work); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"video.part", "script.exe", "video.ytdl", "video.mp4"} {
		if err := os.WriteFile(filepath.Join(work, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(work, "directory.part"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := PrepareWork(work); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(work)
	if err != nil || len(entries) != 2 || entries[0].Name() != "video.part" || entries[1].Name() != "video.ytdl" {
		t.Fatal(entries, err)
	}
}
