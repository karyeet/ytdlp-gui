package tools

import (
	"strings"
	"testing"
)

func TestBoundedDiagnostics(t *testing.T) {
	var d Diagnostics
	if d.Message() != "" {
		t.Fatal("missing error reported")
	}
	d.Write([]byte(strings.Repeat("x", 10000)))
	d.Write([]byte("ERROR: offline\n"))
	if len(d.tail) > 8192 || d.Message() != "offline" {
		t.Fatal("expected a bounded error")
	}
}
