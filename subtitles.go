package main

import (
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

var languageTag = regexp.MustCompile("^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$")

// yt-dlp treats language selectors as regular expressions. Accept only literal
// language tags and include regional variants of each requested language.
func languageSelector(input string) (string, error) {
	invalid := errors.New("Enter comma-separated language codes such as en, es, pt-BR.")
	if len(input) > 512 {
		return "", invalid
	}
	tags := strings.Split(input, ",")
	for i, tag := range tags {
		tag = strings.Trim(tag, " ")
		if !languageTag.MatchString(tag) || strings.EqualFold(tag, "all") {
			return "", invalid
		}
		tags[i] = tag + "(?:-.*)?"
	}
	return strings.Join(tags, ","), nil
}

func (w *window) selectSubtitles(mode string) {
	switch mode {
	case "All":
		w.subtitleLanguages = ""
	case "None":
		w.subtitleLanguages = "none"
	case "Languages":
		names, codes := subtitleFields(w.subtitleLanguages)
		field := widget.NewFormItem("Codes", codes)
		field.HintText = "Edit codes separated by commas. English (en) includes en-US and en-GB."
		dialog.ShowForm("Subtitle languages", "Apply", "Cancel", []*widget.FormItem{widget.NewFormItem("Add", names), field}, func(ok bool) {
			if ok {
				w.subtitleLanguages = codes.Text
				return
			}
			switch w.subtitleLanguages {
			case "":
				w.subtitles.SetSelected("All")
			case "none":
				w.subtitles.SetSelected("None")
			}
		}, w.win)
		w.win.Canvas().Focus(codes)
	}
}

// The list offers shortcuts. The editable codes also support less common
// languages and region-specific tags without a separate language database.
func subtitleFields(current string) (*widget.Select, *widget.Entry) {
	codes := widget.NewEntry()
	codes.SetPlaceHolder("en, es, pt-BR")
	codes.Validator = func(text string) error {
		_, err := languageSelector(text)
		return err
	}
	if current != "none" {
		codes.SetText(current)
	}
	languages := map[string]string{
		"Arabic": "ar", "Chinese": "zh", "Dutch": "nl", "English": "en",
		"French": "fr", "German": "de", "Hindi": "hi", "Indonesian": "id",
		"Italian": "it", "Japanese": "ja", "Korean": "ko", "Polish": "pl",
		"Portuguese": "pt", "Russian": "ru", "Spanish": "es", "Swedish": "sv",
		"Thai": "th", "Turkish": "tr", "Ukrainian": "uk", "Vietnamese": "vi",
	}
	names := widget.NewSelect(slices.Sorted(maps.Keys(languages)), nil)
	names.PlaceHolder = "Choose a language"
	names.OnChanged = func(name string) {
		if name == "" {
			return
		}
		code := languages[name]
		names.ClearSelected()
		for tag := range strings.SplitSeq(codes.Text, ",") {
			if strings.EqualFold(strings.TrimSpace(tag), code) {
				return
			}
		}
		if previous := strings.TrimSpace(codes.Text); previous != "" {
			code = previous + ", " + code
		}
		codes.SetText(code)
	}
	return names, codes
}
