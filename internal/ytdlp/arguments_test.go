package ytdlp

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestArgumentBoundary(t *testing.T) {
	base := Request{Link: "https://example.org/watch?v=a&list=b;id=$4#t=3", Folder: filepath.Join(t.TempDir(), "Music & video"), Media: "Video", Quality: "Best", Format: "MP4"}
	args, err := base.Arguments("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--ignore-config", "--no-plugin-dirs", "--windows-filenames", "--no-overwrites", "before_dl:title:%(title)j", "before_dl:split:%(requested_formats.1.ext&yes|no)s", "after_move:file:%(filepath)j"} {
		if !slices.Contains(args, flag) {
			t.Errorf("missing %s", flag)
		}
	}
	if !slices.Equal(args[len(args)-2:], []string{"--", base.Link}) {
		t.Fatal("lost URL boundary")
	}
	for _, edit := range []func(*Request){
		func(d *Request) { d.Link = "--help" },
		func(d *Request) { d.Media = "Other" },
		func(d *Request) { d.Format = "--help" },
		func(d *Request) { d.Quality = "invalid" },
		func(d *Request) { d.Media = "Audio"; d.Format = "MKV" },
		func(d *Request) { d.Folder = "relative" },
		func(d *Request) { d.Folder = "//host/share" },
		func(d *Request) { d.Folder = base.Folder + "/../other" },
		func(d *Request) { d.Folder = base.Folder + "\n" },
	} {
		d := base
		edit(&d)
		if _, err := d.Arguments("ffmpeg"); err == nil {
			t.Errorf("accepted invalid settings: %+v", d)
		}
	}
}

func TestArguments(t *testing.T) {
	d := Request{Link: "https://example.org/?a=1&b=2", Folder: filepath.Join(t.TempDir(), "my folder"), Media: "Video", Quality: "1080p", Format: "MP4"}
	args, err := d.Arguments("ffmpeg")
	if err != nil || !strings.Contains(args[slices.Index(args, "-f")+1], "bv*[height<=1080]+ba/b[height<=1080]") ||
		slices.Contains(args, d.Folder) || args[slices.Index(args, "--paths")+1] != "." || !slices.Equal(args[len(args)-2:], []string{"--", d.Link}) {
		t.Fatalf("unexpected args %v, error %v", args, err)
	}
	if _, err := d.Arguments(""); err == nil {
		t.Error("missing ffmpeg")
	}
	args, err = d.Arguments("/bin/ffmpeg")
	if err != nil || slices.Contains(args, "--remux-video") || !slices.Contains(args, "--merge-output-format") {
		t.Errorf("MP4 args %v, error %v", args, err)
	}
	d.Media, d.Format = "Audio", "MP3"
	if _, err := d.Arguments(""); err == nil {
		t.Fatal("conversion without FFmpeg")
	}
	args, err = d.Arguments("/bin/ffmpeg")
	if err != nil || !slices.Contains(args, "mp3") || !slices.Contains(args, "-x") || slices.Contains(args, "--remux-video") {
		t.Errorf("audio args %v, error %v", args, err)
	}
}

func TestVideoDefaults(t *testing.T) {
	for _, format := range []string{"Auto", "MP4", "MKV"} {
		d := Request{Link: "https://example.org/video", Folder: t.TempDir(), Media: "Video", Quality: "Best", Format: format, Subtitles: "en"}
		args, err := d.Arguments("ffmpeg")
		if err != nil {
			t.Fatal(err)
		}
		for flag, want := range map[string]string{"--merge-output-format": "mkv", "--sub-langs": "en(?:-.*)?"} {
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
	d := Request{Link: "https://example.org/video", Folder: t.TempDir(), Media: "Video", Quality: "Best", Format: "MP4"}
	for _, bad := range []string{" ", "all", "en,ALL", "none", "en,", ",fr", "--exec", "en.*", "en,-fr", "en|zh", "en\n--help", "en_us", "en-a23456789", strings.Repeat("en,", 180) + "fr"} {
		d.Subtitles = bad
		if _, err := d.Arguments("ffmpeg"); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	d.Subtitles = "en, pt-BR, zh-Hant, fil"
	args, err := d.Arguments("ffmpeg")
	if err != nil || !slices.Contains(args, "--embed-subs") || !slices.Contains(args, "en(?:-.*)?,pt-BR(?:-.*)?,zh-Hant(?:-.*)?,fil(?:-.*)?") {
		t.Fatal("bad language selection", args, err)
	}
	d.Subtitles = ""
	for _, media := range []string{"Video", "Audio"} {
		if media == "Audio" {
			d.Media, d.Format, d.Subtitles = media, "Original", "en"
		}
		args, err = d.Arguments("ffmpeg")
		if err != nil || strings.Contains(strings.Join(args, " "), "-sub") {
			t.Errorf("unexpected subtitle request for %s: %v %v", media, args, err)
		}
	}
}

func TestCodecPreference(t *testing.T) {
	d := Request{Link: "https://example.org/video", Folder: t.TempDir(), Media: "Video", Quality: "720p", Format: "MKV", Subtitles: "en"}
	before, err := d.Arguments("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	d.Codec = "Automatic"
	args, err := d.Arguments("ffmpeg")
	if err != nil || !slices.Equal(args, before) || slices.Contains(args, "-S") || slices.Contains(args, "--format-sort") {
		t.Fatal("Automatic changed the existing selection", args, err)
	}
	for _, name := range []string{"Compatibility", "Highest bitrate", "Efficiency"} {
		d.Codec = name
		args, err := d.Arguments("ffmpeg")
		if err != nil || !strings.Contains(strings.Join(args, " "), "[height<=720]") ||
			!slices.Contains(args, "--embed-subs") ||
			!slices.Equal(args[len(args)-2:], []string{"--", d.Link}) {
			t.Fatal("codec changed the quality limit, container, subtitles or URL boundary", name, args, err)
		}
		if slices.Contains(args, "--remux-video") || args[slices.Index(args, "--merge-output-format")+1] != "mkv" {
			t.Error("embed subtitles directly in MKV for adaptive containers")
		}
	}
	d.Format = "Auto"
	for _, codec := range []string{"Automatic", "Compatibility", "Efficiency", "Highest bitrate"} {
		d.Codec = codec
		_, err := d.Arguments("ffmpeg")
		if err != nil {
			t.Errorf("Auto container with %s: %v", codec, err)
		}
	}
	d.Media, d.Format = "Audio", "Original"
	args, err = d.Arguments("ffmpeg")
	if err != nil || !slices.Contains(args, "bestaudio") || slices.Contains(args, "-S") || slices.Contains(args, "--format-sort") {
		t.Fatal("video codec affected audio selection", args, err)
	}
	for _, bad := range []string{"--exec", "Quality", "res,br", "Automatic\n--help"} {
		d.Codec = bad
		if _, err := d.Arguments("ffmpeg"); err == nil {
			t.Errorf("accepted unknown codec preference %q", bad)
		}
	}
}

func TestLegacyVideoContainersAreIgnored(t *testing.T) {
	d := Request{Link: "https://example.org/movie", Folder: t.TempDir(), Media: "Video", Quality: "Best", Codec: "Automatic", Format: "Auto"}
	want, err := d.Arguments("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"MP4", "MKV"} {
		d.Format = format
		got, err := d.Arguments("ffmpeg")
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("legacy %s override: %v, %v", format, got, err)
		}
	}
}

func TestAudioProfileArguments(t *testing.T) {
	d := Request{Link: "https://example.org/audio", Folder: t.TempDir(), Media: "Audio", Quality: "1080p", Subtitles: "en", Format: "Auto"}
	for _, codec := range CodecFormats {
		d.Codec = codec
		args, err := d.Arguments("ffmpeg")
		if err != nil {
			t.Fatal(codec, err)
		}
		if !slices.Contains(args, "-x") || slices.Contains(args, "--embed-subs") || strings.Contains(strings.Join(args, " "), "[height") || !slices.Equal(args[len(args)-2:], []string{"--", d.Link}) {
			t.Fatal(codec, args)
		}
		if _, err := d.Arguments(""); err == nil {
			t.Fatal("audio extraction without FFmpeg")
		}
	}
	for _, bad := range []string{"WebM", "--exec", "MP4", ""} {
		d.Format = bad
		if _, err := d.Arguments("ffmpeg"); err == nil {
			t.Fatal("invalid audio format", bad)
		}
	}
}
