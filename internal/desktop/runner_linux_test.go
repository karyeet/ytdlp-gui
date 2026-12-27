package desktop

import (
	"testing"

	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func TestBlockedExecutables(t *testing.T) {
	stubTool(t, "command")
	d := download{Link: "https://example.org", Folder: t.TempDir(), Media: "Video", Quality: "Best", Format: "MP4"}
	if err := d.run(t.Context(), func(ytdlp.Progress) {}); err != nil {
		t.Fatal(err)
	}
}
