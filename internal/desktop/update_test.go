package desktop

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (fn transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestCheckUpdate(t *testing.T) {
	for _, tc := range []struct{ current, body, want string }{
		{"v1.9.1", `{"tag_name":"v1.10.0","html_url":"https://untrusted.invalid"}`, "v1.10.0"},
		{"v1.0.0", `{"tag_name":"v1.0.1"}`, "v1.0.1"},
		{"v2.0.0", `{"tag_name":"v1.9.9"}`, ""},
		{"v1.0.0", `{"tag_name":"v1.0.0"}`, ""},
		{"v1.0.0", `{"tag_name":"v2.0.0","draft":true}`, ""},
		{"v1.0.0", `{"tag_name":"v2.0.0","prerelease":true}`, ""},
		{"v1.0.0", `{"tag_name":"v2.0.0-rc1"}`, ""},
		{"v1.0.0", `{"tag_name":"v02.0.0"}`, ""},
		{"v1.0.0", `{"tag_name":"v1.0.1/../../other"}`, ""},
		{"v1.0.0", "bad JSON", ""},
		{"dev", `{"tag_name":"v1.2.3"}`, ""},
	} {
		client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			if tc.current == "dev" || r.URL.Host != "api.github.com" || r.URL.Path != "/repos/"+repository+"/releases/latest" {
				t.Fatalf("unexpected update request: %v", r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		if got := checkUpdate(context.Background(), client, tc.current); got != tc.want {
			t.Errorf("checkUpdate(%s, %s) = %q, want %q", tc.current, tc.body, got, tc.want)
		}
	}
}
