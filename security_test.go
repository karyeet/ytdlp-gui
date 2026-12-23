package main

import (
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestUntrustedLinks(t *testing.T) {
	for _, s := range []string{"https://example.org/?q=%00", "https://example.org/a%0d%0a", "https://example.org/?q=%GG", "https://example.org:99999", "https://example.org:0", "https://example.org/path\\name", "https://example.org/\u202eabc", "https://example.org/a\x80", "https://example.org/a\u00a0b", "https://example.org/" + strings.Repeat("a", 17000)} {
		if validLink(s) {
			t.Errorf("accepted malformed link: %.70q", s)
		}
	}
	for _, s := range []string{"https://example.org/café?a=one%20two&b=$2#start", "https://[::1]:8080/a?q=100%25", "https://localhost/?v=A+B;C"} {
		if !validLink(s) {
			t.Errorf("rejected valid URL %q", s)
		}
	}
}

func TestArgumentBoundary(t *testing.T) {
	base := download{"https://example.org/watch?v=a&list=b;id=$4#t=3", filepath.Join(t.TempDir(), "Music & video"), "Video", "Best", "MP4", ""}
	args, err := base.arguments("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--ignore-config", "--no-plugin-dirs", "--windows-filenames", "--no-overwrites", "before_dl:title:%(title)j", "after_move:file:%(filepath)j"} {
		if !slices.Contains(args, flag) {
			t.Errorf("missing %s", flag)
		}
	}
	if !slices.Equal(args[len(args)-2:], []string{"--", base.link}) {
		t.Fatal("lost URL boundary")
	}
	for _, edit := range []func(*download){
		func(d *download) { d.link = "--help" },
		func(d *download) { d.media = "Other" },
		func(d *download) { d.format = "--help" },
		func(d *download) { d.quality = "invalid" },
		func(d *download) { d.media = "Audio"; d.format = "MKV" },
		func(d *download) { d.folder = "relative" },
		func(d *download) { d.folder = "//host/share" },
		func(d *download) { d.folder = base.folder + "/../other" },
		func(d *download) { d.folder = base.folder + "\n" },
	} {
		d := base
		edit(&d)
		if _, err := d.arguments("ffmpeg"); err == nil {
			t.Errorf("accepted invalid settings: %+v", d)
		}
	}
}

func TestDisplayBoundaries(t *testing.T) {
	var j item
	body := `title:"First\nfile:/x\u202e"
meta:{"duration_string":"3:10","uploader":"An\u0000artist\u202e"}
title:unquoted
file:not-json
progress: 30%` + "\x1b"
	_, err := readProgress(strings.NewReader(body), j.update)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(j.title, "First") || j.file != "" || strings.ContainsAny(j.title+j.status+j.meta.Uploader, "\n\u202e\x00\x1b") {
		t.Fatalf("unsafe result: %+v", j)
	}
	_, err = readProgress(strings.NewReader("title:"+strings.Repeat("z", 2<<20)), j.update)
	if err == nil {
		t.Fatal("oversized record accepted")
	}
}

func TestReleaseBoundary(t *testing.T) {
	for _, body := range []string{`{"tag_name":"v2.0.0"} {}`, `{"tag_name":"v2.0.0"}` + strings.Repeat(" ", 1<<20), "redirect"} {
		requests := 0
		client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			requests++
			if body == "redirect" && requests == 1 {
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://example.org/other"}}, Body: http.NoBody, Request: r}, nil
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		if checkUpdate(t.Context(), client, "v1.0.0") != "" || requests != 1 {
			t.Error("accepted invalid response or followed redirect")
		}
	}
	u, err := url.Parse(releaseURL("v1.0.0"))
	if err != nil || u.Host != "github.com" || u.Scheme != "https" {
		t.Fatal("unsafe release destination")
	}
}
