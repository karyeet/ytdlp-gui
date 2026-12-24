// Package validate checks untrusted URLs, paths and text for display.
package validate

import (
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func unsafeRune(r rune) bool {
	// Exclude controls, line breaks and bidirectional formatting overrides.
	return unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

func DisplayText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 1024 {
			b.WriteRune('\u2026')
			break
		}
		if unsafeRune(r) {
			r = ' '
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func Link(link string) bool {
	if len(link) > 16<<10 || strings.ContainsAny(link, "\\\"<>") || strings.IndexFunc(link, unicode.IsSpace) >= 0 {
		return false
	}
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return false
		}
	}
	// Check escaped controls too, but preserve the original URL as a single argument.
	decoded, err := url.PathUnescape(link)
	return err == nil && utf8.ValidString(decoded) && strings.IndexFunc(decoded, unsafeRune) < 0
}

func LocalPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path &&
		!strings.HasPrefix(filepath.ToSlash(path), "//") && !strings.HasPrefix(path, `\\`) &&
		utf8.ValidString(path) && strings.IndexFunc(path, unsafeRune) < 0
}

func OutputPath(folder, path string) bool {
	return LocalPath(path) && filepath.Dir(path) == folder && filepath.IsLocal(filepath.Base(path)) && !strings.Contains(filepath.Base(path), ":")
}

func Inside(dir, folder string) bool {
	rel, err := filepath.Rel(dir, folder)
	return err == nil && filepath.IsLocal(rel)
}
