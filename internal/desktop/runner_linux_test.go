package desktop

import (
	"testing"

	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func TestBlockedExecutables(t *testing.T) {
	stubTool(t, "command")
	d := download{"https://example.org", t.TempDir(), "Video", "Best", "MP4", ""}
	if err := d.run(t.Context(), func(ytdlp.Progress) {}); err != nil {
		t.Fatal(err)
	}
}
