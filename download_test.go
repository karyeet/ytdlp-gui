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
	d := download{"https://example.org/?a=1&b=2", filepath.Join(t.TempDir(), "my folder"), "Video", "1080p", "MP4", ""}
	args, err := d.arguments("ffmpeg")
	if err != nil || !slices.Contains(args, "bv*[height<=1080]+ba/b[height<=1080]") ||
		slices.Contains(args, d.folder) || args[slices.Index(args, "--paths")+1] != "." || !slices.Equal(args[len(args)-2:], []string{"--", d.link}) {
		t.Fatalf("unexpected args %v, error %v", args, err)
	}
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

func TestVideoDefaults(t *testing.T) {
	if !slices.Equal(videoFormats, []string{"MP4", "MKV"}) {
		t.Errorf("unexpected video formats %v", videoFormats)
	}
	for _, format := range []string{"MP4", "MKV"} {
		d := download{link: "https://example.org/video", folder: t.TempDir(), media: "Video", quality: "Best", format: format, subtitles: "en"}
		args, err := d.arguments("ffmpeg")
		if err != nil {
			t.Fatal(err)
		}
		for flag, want := range map[string]string{"--merge-output-format": strings.ToLower(format), "--remux-video": strings.ToLower(format), "--sub-langs": "en(?:-.*)?"} {
			if i := slices.Index(args, flag); i < 0 || args[i+1] != want {
				t.Errorf("%s missing %s %s", format, flag, want)
			}
		}
		if !slices.Contains(args, "--embed-subs") || slices.Contains(args, "--write-auto-subs") {
			t.Errorf("%s should embed published subtitles", format)
		}
	}
}

func TestSubtitleArguments(t *testing.T) {
	d := download{link: "https://example.org/video", folder: t.TempDir(), media: "Video", quality: "Best", format: "MP4"}
	for _, bad := range []string{" ", "all", "en,ALL", "none", "en,", ",fr", "--exec", "en.*", "en,-fr", "en|zh", "en\n--help", "en_us", "en-a23456789", strings.Repeat("en,", 180) + "fr"} {
		d.subtitles = bad
		if _, err := d.arguments("ffmpeg"); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	d.subtitles = "en, pt-BR, zh-Hant, fil"
	args, err := d.arguments("ffmpeg")
	if err != nil || !slices.Contains(args, "--embed-subs") || !slices.Contains(args, "en(?:-.*)?,pt-BR(?:-.*)?,zh-Hant(?:-.*)?,fil(?:-.*)?") {
		t.Fatal("bad language selection", args, err)
	}
	d.subtitles = ""
	for _, media := range []string{"Video", "Audio"} {
		if media == "Audio" {
			d.media, d.format, d.subtitles = media, "Original", "en"
		}
		args, err = d.arguments("ffmpeg")
		if err != nil || strings.Contains(strings.Join(args, " "), "-sub") {
			t.Errorf("unexpected subtitle request for %s: %v %v", media, args, err)
		}
	}
}
