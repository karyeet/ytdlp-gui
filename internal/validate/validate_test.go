package validate

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLinks(t *testing.T) {
	for _, link := range []string{"https://example.org/watch?v=1&list=2", "http://localhost:8080/a"} {
		if !Link(link) {
			t.Errorf("rejected %q", link)
		}
	}
	for _, link := range []string{"--exec", "https://", "https://user:pw@host", "file:///a", "http://example.org/one two", "https://example.org/\n--exec"} {
		if Link(link) {
			t.Errorf("accepted %q", link)
		}
	}
}

func TestUntrustedLinks(t *testing.T) {
	for _, s := range []string{"https://example.org/?q=%00", "https://example.org/a%0d%0a", "https://example.org/?q=%GG", "https://example.org:99999", "https://example.org:0", "https://example.org/path\\name", "https://example.org/\u202eabc", "https://example.org/a\x80", "https://example.org/a\u00a0b", "https://example.org/" + strings.Repeat("a", 17000)} {
		if Link(s) {
			t.Errorf("accepted malformed link: %.70q", s)
		}
	}
	for _, s := range []string{"https://example.org/café?a=one%20two&b=$2#start", "https://[::1]:8080/a?q=100%25", "https://localhost/?v=A+B;C"} {
		if !Link(s) {
			t.Errorf("rejected valid URL %q", s)
		}
	}
}

func TestDisplayLimit(t *testing.T) {
	s := DisplayText(strings.Repeat("演奏", 2048))
	if len(s) > 1030 || !strings.HasSuffix(s, "…") {
		t.Fatal("long display strings should be clipped")
	}
}

func TestOutputBoundary(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "video.mp4")
	if !Inside(dir, file) || !OutputPath(dir, file) {
		t.Fatal("rejected direct child")
	}
	for _, path := range []string{"relative", filepath.Join(dir, "video.mp4:stream"), filepath.Join(dir, "child", "video.mp4"), dir} {
		if OutputPath(dir, path) {
			t.Error("unsafe file accepted", path)
		}
	}
	if Inside(dir, dir+"-other") {
		t.Error("sibling mistaken for child")
	}
}

func TestDisplayControls(t *testing.T) {
	if got := DisplayText("  one\nline\u202e!  "); got != "one line !" {
		t.Fatalf("unsafe display text %q", got)
	}
}
