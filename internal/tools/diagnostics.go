package tools

import (
	"strings"

	"github.com/karyeet/ytdlp-gui/internal/validate"
)

// Keep stderr diagnostics separate from the structured stdout protocol.
type Diagnostics struct{ tail []byte }

func (d *Diagnostics) Write(p []byte) (int, error) {
	const limit = 8192
	n := len(p)
	if n >= limit {
		d.tail = d.tail[:0]
		p = p[n-limit:]
	}
	d.tail = append(d.tail, p...)
	if len(d.tail) > limit {
		d.tail = d.tail[len(d.tail)-limit:]
	}
	return n, nil
}

func (d Diagnostics) Message() string {
	_, msg, ok := strings.Cut(string(d.tail), "ERROR:")
	if !ok {
		return ""
	}
	return validate.DisplayText(msg)
}
