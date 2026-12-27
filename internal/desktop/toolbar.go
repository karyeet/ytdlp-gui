package desktop

import (
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/karyeet/ytdlp-gui/internal/validate"
	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func (w *window) toolbar() fyne.CanvasObject {
	paste := widget.NewButtonWithIcon("Paste Link", theme.ContentPasteIcon(), func() {
		w.add(w.win.Clipboard().Content())
	})
	paste.Importance = widget.HighImportance
	w.quality = widget.NewSelect(ytdlp.Qualities, nil)
	w.quality.SetSelectedIndex(0)
	w.format = widget.NewSelect(ytdlp.VideoFormats, nil)
	w.codec = widget.NewSelect(ytdlp.CodecFormats, nil)
	w.codec.PlaceHolder = "Highest bitrate"
	w.codec.SetSelectedIndex(0)
	w.codec.SetSelected(w.app.Preferences().String("codec"))
	w.codec.OnChanged = func(value string) {
		w.app.Preferences().SetString("codec", value)
		w.updateFormat()
	}
	w.subtitles = widget.NewSelect([]string{"None", "Languages"}, nil)
	w.subtitles.PlaceHolder = "Languages"
	w.subtitles.OnChanged = w.selectSubtitles
	w.subtitles.SetSelected("None")
	w.media = widget.NewSelect(ytdlp.MediaTypes, func(media string) {
		if media == "Audio" {
			w.quality.Disable()
			w.codec.Disable()
			w.subtitles.Disable()
		} else {
			w.quality.Enable()
			w.codec.Enable()
			w.subtitles.Enable()
		}
		w.updateFormat()
	})
	w.media.PlaceHolder = "Video"
	w.quality.PlaceHolder = "2160p"
	w.format.PlaceHolder = "Original"
	w.media.SetSelectedIndex(0)
	w.folder = restorePath(w.app.Preferences().String("folder"))
	if !validate.LocalPath(w.folder) {
		home, _ := os.UserHomeDir()
		if portableRoot != "" {
			home = portableRoot
		}
		w.folder = filepath.Join(home, "Downloads")
	}
	folder := quietButton("", theme.MenuDropDownIcon(), nil)
	w.folderButton = folder
	folder.IconPlacement = widget.ButtonIconTrailingText
	w.updateFolderLabel()
	folder.OnTapped = w.chooseFolder
	open := quietButton("", theme.FolderOpenIcon(), func() { w.openFolder(w.folder) })
	controls := container.New(layout.NewCustomPaddedHBoxLayout(2), paste, layout.NewSpacer(), w.media, caption("Quality"), w.quality, w.format, caption("Subtitles"), w.subtitles, caption("Save to"), folder, layout.NewSpacer(), open)
	return container.NewPadded(container.NewPadded(controls))
}

func caption(text string) *widget.Label {
	label := widget.NewLabel(text)
	label.Importance = widget.LowImportance
	return label
}

func (w *window) updateFormat() {
	w.format.Enable()
	w.format.Options = ytdlp.VideoFormats
	if w.media.Selected == "Audio" {
		w.format.Options = ytdlp.AudioFormats
	} else if fixed := ytdlp.VideoContainer(w.codec.Selected); fixed != "" {
		w.format.Options = []string{fixed}
		w.format.Disable()
	}
	w.format.SetSelectedIndex(0)
	w.format.Refresh()
}
