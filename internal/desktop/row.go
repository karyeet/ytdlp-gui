package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

var playIndicator = fyne.NewStaticResource("play.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><path d="M5 2 L18 10 L5 18 Z" stroke="#444" stroke-width="0.8" fill="#fff"/></svg>`))

type row struct {
	retry *widget.Check
	widget.BaseWidget
	icon           *widget.Icon
	cover          *canvas.Image
	title, detail  *widget.Label
	action, remove *widget.Button
}

func newRow() fyne.CanvasObject {
	r := &row{
		retry:  widget.NewCheck("Auto-retry", nil),
		icon:   widget.NewIcon(theme.MediaVideoIcon()),
		title:  widget.NewLabel(""),
		cover:  canvas.NewImageFromImage(nil),
		detail: widget.NewLabel(""),
		action: widget.NewButton("Cancel", nil),
		remove: quietButton("", theme.DeleteIcon(), nil),
	}
	r.cover.FillMode = canvas.ImageFillStretch
	r.cover.Hide()
	r.title.Truncation = fyne.TextTruncateEllipsis
	r.detail.Truncation = fyne.TextTruncateEllipsis
	r.detail.SizeName = theme.SizeNameCaptionText
	r.action.Importance = widget.LowImportance
	r.ExtendBaseWidget(r)
	return r
}

func (r *row) CreateRenderer() fyne.WidgetRenderer {
	tile := canvas.NewRectangle(theme.Color(theme.ColorNameBackground))
	tile.CornerRadius = 2
	art := container.NewGridWrap(fyne.NewSize(72, 40.5), container.NewStack(tile, r.cover, container.NewCenter(r.icon)))
	content := container.NewPadded(container.NewBorder(nil, nil, container.NewCenter(art),
		container.NewCenter(container.NewHBox(r.retry, r.action, r.remove)), container.New(layout.NewCustomPaddedVBoxLayout(-8), r.title, r.detail)))
	return widget.NewSimpleRenderer(content)
}

func (j *item) description() string {
	fields := []string{}
	// Keep progress visible when long metadata is truncated on narrow windows.
	if j.state == active {
		fields = append(fields, j.status)
	}
	if j.state == retrying {
		fields = append(fields, fmt.Sprintf("Retry %d/%d at %s", j.attempts, maxRetries, time.UnixMilli(j.retryAt).Format("15:04:05")))
	}
	// Older audio jobs used a manual format and ignored the codec control.
	if j.Media == "Video" || j.Format == "Auto" {
		profile := j.Codec
		if profile == "" {
			profile = "Automatic"
		}
		fields = append(fields, profile)
	}
	if j.meta.Duration != "" {
		fields = append(fields, j.meta.Duration)
	}
	if j.bytes > 0 {
		fields = append(fields, fmt.Sprintf("%.1f MB", float64(j.bytes)/1e6))
	}
	if ext := filepath.Ext(j.file); ext != "" {
		fields = append(fields, strings.ToUpper(ext[1:]))
	} else if j.Media == "Audio" && j.Format != "Auto" {
		fields = append(fields, j.Format)
	}
	if j.Media == "Video" {
		quality := j.Quality
		if j.meta.Height > 0 {
			quality = fmt.Sprintf("%dp", j.meta.Height)
		}
		fields = append(fields, quality)
		if j.meta.FPS > 0 {
			fields = append(fields, fmt.Sprintf("%.0f fps", j.meta.FPS))
		}
	}
	if j.meta.Uploader != "" {
		fields = append(fields, j.meta.Uploader)
	}
	if j.state != active && (j.state != completed || j.status == "File missing or changed") {
		fields = append(fields, j.status)
	}
	return strings.Join(fields, "  ·  ")
}
