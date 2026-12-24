package desktop

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func TestDisplayBoundaries(t *testing.T) {
	var j item
	body := `title:"First\nfile:/x\u202e"
meta:{"duration_string":"3:10","uploader":"An\u0000artist\u202e"}
title:unquoted
file:not-json
progress: 30%` + "\x1b"
	_, err := ytdlp.ReadProgress(strings.NewReader(body), j.update)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(j.title, "First") || j.file != "" || strings.ContainsAny(j.title+j.status+j.meta.Uploader, "\n\u202e\x00\x1b") {
		t.Fatalf("unsafe result: %+v", j)
	}
	_, err = ytdlp.ReadProgress(strings.NewReader("title:"+strings.Repeat("z", 2<<20)), j.update)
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
