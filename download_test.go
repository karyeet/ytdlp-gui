package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLinks(t *testing.T) {
	for _, link := range []string{"https://example.org/watch?v=1&list=2", "http://localhost:8080/a"} {
		if !validLink(link) {
			t.Errorf("rejected %q", link)
		}
	}
	for _, link := range []string{"--exec", "https://", "https://user:pw@host", "file:///a", "http://example.org/one two", "https://example.org/\n--exec"} {
		if validLink(link) {
			t.Errorf("accepted %q", link)
		}
	}
}

func TestArguments(t *testing.T) {
	d := download{"https://example.org/?a=1&b=2", filepath.Join(t.TempDir(), "my folder"), "Video", "1080p", "Auto"}
	args, err := d.arguments("")
	if err != nil || !slices.Contains(args, "b[height<=1080]") ||
		slices.Contains(args, d.folder) || args[slices.Index(args, "--paths")+1] != "." || !slices.Equal(args[len(args)-2:], []string{"--", d.link}) {
		t.Fatalf("unexpected args %v, error %v", args, err)
	}
	d.format = "MP4"
	if _, err := d.arguments(""); err == nil {
		t.Error("missing ffmpeg")
	}
	args, err = d.arguments("/bin/ffmpeg")
	if err != nil || !slices.Contains(args, "--remux-video") || !slices.Contains(args, "bv*[height<=1080]+ba/b[height<=1080]") {
		t.Errorf("MP4 args %v, error %v", args, err)
	}
	d.media, d.format = "Audio", "MP3"
	args, err = d.arguments("/bin/ffmpeg")
	if err != nil || !slices.Contains(args, "mp3") || !slices.Contains(args, "-x") || slices.Contains(args, "--remux-video") {
		t.Errorf("audio args %v, error %v", args, err)
	}
}

func TestProgress(t *testing.T) {
	var events []progress
	failure, err := readProgress(strings.NewReader("log\ntitle:\"Song: 演奏\"\r\nprogress: 12%\nfile:\"/Music/test.mp3\"\nERROR: not available\n"),
		func(p progress) { events = append(events, p) })
	if err != nil || failure != "not available" || !slices.Equal(events, []progress{
		{title: "Song: 演奏"}, {status: "12%"}, {title: "test.mp3", file: "/Music/test.mp3"},
	}) {
		t.Fatalf("unexpected progress: %v, %s, %v", events, failure, err)
	}
}
