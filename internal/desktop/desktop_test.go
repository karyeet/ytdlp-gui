package desktop

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/karyeet/ytdlp-gui/internal/ytdlp"
)

func desktop(t *testing.T) *window {
	a := test.NewApp()
	t.Cleanup(a.Quit)
	a.Settings().SetTheme(greenTheme{theme.LightTheme()})
	w := &window{app: a, win: a.NewWindow("Library")}
	t.Cleanup(func() {
		for _, win := range a.Driver().AllWindows() {
			if win == w.win {
				w.win.Close()
			}
		}
	})
	w.win.SetContent(w.content())
	w.win.Resize(fyne.NewSize(900, 540))
	w.win.Show()
	return w
}

func button(t *testing.T, root fyne.CanvasObject, name string) *widget.Button {
	t.Helper()
	var find func(fyne.CanvasObject) *widget.Button
	find = func(o fyne.CanvasObject) *widget.Button {
		switch v := o.(type) {
		case *widget.Button:
			if v.Text == name || v.Icon != nil && v.Icon.Name() == name {
				return v
			}
		case *widget.Entry:
			if v.ActionItem != nil {
				return find(v.ActionItem)
			}
		case fyne.Widget:
			for _, child := range test.WidgetRenderer(v).Objects() {
				if b := find(child); b != nil {
					return b
				}
			}
		case *fyne.Container:
			for _, child := range v.Objects {
				if b := find(child); b != nil {
					return b
				}
			}
		}
		return nil
	}
	if b := find(root); b != nil {
		return b
	}
	t.Fatalf("missing button %q", name)
	return nil
}

func TestCompactWindow(t *testing.T) {
	w := desktop(t)
	if size := w.win.Content().MinSize(); size.Width > 800 {
		t.Errorf("toolbar must fit in 800 logical pixels, got %v", size)
	}
	if h := newRow().MinSize().Height; h > 62 {
		t.Errorf("row too tall for a compact list: %v", h)
	}
	button(t, w.win.Content(), "Go")
}

func TestFooterAndQueueSettings(t *testing.T) {
	w := desktop(t)
	w.jobs = queue{{state: active, download: download{Media: "Video"}}}
	w.refresh()
	root := w.win.Content()
	test.Tap(button(t, root, "Video"))
	w.media.SetSelected("Audio")
	w.codec.SetSelected("Efficiency")
	w.entry.SetText("  https://example.org/song  ")
	test.Tap(button(t, root, "Go"))
	if len(w.jobs) != 2 || w.filter != "All" || w.entry.Text != "" {
		t.Fatal("Go must queue once, show the item and reset the field")
	}
	w.media.SetSelected("Video")
	w.quality.SetSelected("720p")
	w.entry.SetText("https://example.org/movie")
	w.entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if len(w.jobs) != 3 || w.jobs[1].Link != "https://example.org/song" || w.jobs[1].Codec != "Efficiency" || w.jobs[1].Format != "Auto" || w.jobs[2].Quality != "720p" || w.jobs[2].Format != "Auto" {
		t.Fatal("per-item settings changed")
	}
	w.entry.SetText("draft")
	test.Tap(button(t, root, theme.NavigateBackIcon().Name()))
	if w.entry.Text != w.jobs[2].Link {
		t.Fatal("expected latest URL")
	}
	test.Tap(button(t, root, theme.NavigateNextIcon().Name()))
	if w.entry.Text != "draft" {
		t.Fatal("lost draft")
	}
	test.Tap(button(t, root, theme.CancelIcon().Name()))
	if w.entry.Text != "" || len(w.jobs) != 3 {
		t.Fatal("clearing must not submit")
	}
}

func TestCompletedTitle(t *testing.T) {
	j := item{title: "Original title", cancel: func() {}}
	_, err := ytdlp.ReadProgress(strings.NewReader("file:\"/downloads/Original title [42].mp4\"\n"), j.update)
	if err != nil {
		t.Fatal(err)
	}
	j.finish(nil)
	if j.title != "Original title" || j.file == "" || j.state != completed {
		t.Fatalf("keep display title separate from saved path: %v", j.title)
	}
}

func TestFilterActions(t *testing.T) {
	w := desktop(t)
	w.jobs = queue{{state: active, download: download{Media: "Video"}}, {state: canceled, download: download{Media: "Audio"}}, {state: failed, download: download{Media: "Audio"}}, {state: completed, download: download{Media: "Video"}}}
	w.refresh()
	test.Tap(button(t, w.win.Content(), "Audio"))
	if len(w.visible) != 2 {
		t.Fatal("wrong audio count")
	}
	test.Tap(button(t, w.win.Content(), "Clear finished"))
	if w.count.Text != "1 item" || len(w.jobs) != 2 || w.visible[0].state != failed {
		t.Fatal("active and retryable items should survive")
	}
	w.list.Select(0)
	if w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("expected details")
	}
}

func TestCannotQueueInvalidOrClosing(t *testing.T) {
	w := desktop(t)
	w.add("--help")
	if len(w.jobs) != 0 || w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("invalid URL must show a message")
	}
	w.closing = true
	w.add("https://example.org")
	if len(w.jobs) != 0 {
		t.Fatal("accepted link while closing")
	}
}

func TestUpdateFailures(t *testing.T) {
	for _, code := range []int{0, 404, 429} {
		client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			if code == 0 {
				return nil, errors.New("offline")
			}
			return &http.Response{StatusCode: code, Body: http.NoBody}, nil
		})}
		if checkUpdate(context.Background(), client, "v1.0.0") != "" {
			t.Fatal("update on error")
		}
	}
	if releaseURL("v2.0.0") != "https://github.com/"+repository+"/releases/tag/v2.0.0" {
		t.Fatal("unexpected release URL")
	}
}

func TestStateTabs(t *testing.T) {
	w := desktop(t)
	w.jobs = queue{{state: active}, {state: waiting}, {state: failed}, {state: completed}, {state: canceled}}
	w.refresh()
	for tab, n := range map[string]int{"In progress": 2, "Finished": 1, "Failed": 1, "All": 5} {
		test.Tap(button(t, w.win.Content(), tab))
		if len(w.visible) != n {
			t.Errorf("%s: got %d, want %d", tab, len(w.visible), n)
		}
	}
}

func TestSubtitleSelection(t *testing.T) {
	w := desktop(t)
	w.jobs = queue{{state: active}}
	if !slices.Equal(w.subtitles.Options, []string{"None", "Languages"}) || w.subtitles.Selected != "None" || w.subtitles.Disabled() || w.win.Canvas().Overlays().Top() != nil {
		t.Fatal("subtitles should default to None without opening the dialog")
	}
	w.add("https://example.org/default")
	w.subtitles.SetSelected("None")
	w.add("https://example.org/none")
	choose := func() *widget.Entry {
		t.Helper()
		w.subtitles.SetSelected("Languages")
		entry, ok := w.win.Canvas().Focused().(*widget.Entry)
		if !ok {
			t.Fatal("focus should be on language selection")
		}
		return entry
	}
	tap := func(label string) { test.Tap(button(t, w.win.Canvas().Overlays().Top(), label)) }
	choose()
	tap("Cancel")
	if w.subtitles.Selected != "None" {
		t.Fatal("cancel changed None")
	}
	e := choose()
	e.SetText("en,.*")
	tap("Apply")
	if w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("invalid language selection accepted")
	}
	e.SetText("en, fr, pt-BR")
	tap("Apply")
	if w.win.Canvas().Overlays().Top() != nil {
		t.Fatal("valid selection rejected")
	}
	if e := choose(); e.Text != "en, fr, pt-BR" {
		t.Errorf("lost language selection %q", e.Text)
	}
	tap("Cancel")
	w.media.SetSelected("Audio")
	if !w.subtitles.Disabled() {
		t.Fatal("subtitles enabled for audio")
	}
	w.media.SetSelected("Video")
	if w.subtitles.Disabled() || w.subtitles.Selected != "Languages" {
		t.Fatal("video settings lost")
	}
	w.add("https://example.org/some")
	w.subtitles.SetSelected("None")
	if w.jobs[1].Subtitles != "" || w.jobs[1].Format != "Auto" || w.jobs[2].Subtitles != "" || w.jobs[3].Subtitles != "en, fr, pt-BR" || w.jobs[3].Format != "Auto" {
		t.Fatal("each job must keep its own subtitles with automatic video output")
	}
}

func TestLanguageChoices(t *testing.T) {
	desktop(t)
	names, codes := subtitleFields("pt-BR, EN")
	names.SetSelected("English")
	names.SetSelected("Spanish")
	names.SetSelected("Japanese")
	if codes.Text != "pt-BR, EN, es, ja" || names.Selected != "" {
		t.Fatalf("adding by name dropped or duplicated tags: %q", codes.Text)
	}
	names, codes = subtitleFields("")
	if codes.Text != "" || codes.Validate() == nil {
		t.Fatal("need at least one language")
	}
	names.SetSelected("French")
	if codes.Text != "fr" || codes.Validate() != nil {
		t.Fatalf("first choice: %q", codes.Text)
	}
}

func TestSubtitleLabelFits(t *testing.T) {
	w := desktop(t)
	// Fyne sizes a select from its placeholder, even after a choice is made.
	for _, option := range w.subtitles.Options {
		reference := widget.NewSelect(nil, nil)
		reference.PlaceHolder = option
		if w.subtitles.Size().Width < reference.MinSize().Width {
			t.Errorf("toolbar clips %q: have %v, need %v", option, w.subtitles.Size().Width, reference.MinSize().Width)
		}
	}
	w.media.SetSelected("Audio")
	if size := w.win.Content().MinSize(); size.Width > 800 {
		t.Errorf("audio toolbar is too wide: %v", size)
	}
}

func TestCodecFormat(t *testing.T) {
	w := desktop(t)
	want := []string{"Automatic", "Highest bitrate", "Compatibility", "Efficiency"}
	if !strings.Contains(test.RenderToMarkup(w.win.Canvas()), "Codec Format") ||
		!slices.Equal(w.codec.Options, want) || w.codec.Selected != "Automatic" || w.codec.Disabled() {
		t.Fatal("missing codec choices or wrong initial selection")
	}
	for _, name := range want {
		w.codec.SetSelected(name)
		ref := widget.NewSelect(nil, nil)
		ref.PlaceHolder = name
		if w.codec.Size().Width < ref.MinSize().Width || w.win.Content().MinSize().Width > 800 {
			t.Errorf("codec choice %q does not fit", name)
		}
	}
	w.media.SetSelected("Audio")
	if w.codec.Disabled() || w.codec.Selected != "Efficiency" {
		t.Fatal("audio mode needs the shared codec selector")
	}
	w.media.SetSelected("Video")
	if w.codec.Disabled() || w.codec.Selected != "Efficiency" {
		t.Fatal("lost codec when switching media")
	}
	w.toolbar()
	if w.codec.Selected != "Efficiency" {
		t.Fatal("did not remember codec preference")
	}
	w.app.Preferences().SetString("codec", "--exec")
	w.toolbar()
	if w.codec.Selected != "Automatic" {
		t.Fatal("unsafe preference did not fall back to Automatic")
	}
}

func TestAudioProfiles(t *testing.T) {
	w := desktop(t)
	w.store = openTestQueue(t, t.TempDir())
	w.folder = t.TempDir()
	w.jobs = queue{{id: newID(), state: active, download: download{Link: "https://example.org/legacy", Folder: w.folder, Media: "Audio", Quality: "Best", Format: "M4A", Codec: "Efficiency"}}}
	w.media.SetSelected("Audio")
	if strings.Contains(test.RenderToMarkup(w.win.Canvas()), "Original") {
		t.Error("separate audio format dropdown is still visible")
	}
	for _, profile := range ytdlp.CodecFormats {
		w.codec.SetSelected(profile)
		w.add("https://example.org/song")
	}
	w.media.SetSelected("Video")
	w.codec.SetSelected("Automatic")
	jobs, _, err := w.store.load()
	if err != nil || len(jobs) != 1+len(ytdlp.CodecFormats) {
		t.Fatal(err, len(jobs))
	}
	if jobs[0].Format != "M4A" || strings.Contains(jobs[0].description(), "Efficiency") {
		t.Fatal("legacy audio was relabeled", jobs[0].description())
	}
	for i, profile := range ytdlp.CodecFormats {
		j := jobs[i+1]
		if j.Media != "Audio" || j.Format != "Auto" || j.Codec != profile || !strings.Contains(j.description(), profile) || strings.Contains(j.description(), "  ·  Auto  ·  ") {
			t.Errorf("missing audio profile %q after restart: %s", profile, j.description())
		}
	}
}

func TestQueueCodecFormat(t *testing.T) {
	w := desktop(t)
	w.store = openTestQueue(t, t.TempDir())
	w.folder = t.TempDir()
	// Keep the single worker occupied while the user queues a batch.
	w.jobs = queue{{id: newID(), state: active, download: download{
		Link: "https://example.org/first", Folder: w.folder, Media: "Video", Quality: "Best", Format: "MP4",
	}}}
	w.codec.SetSelected("Highest bitrate")
	w.add("https://example.org/a\nhttps://example.org/b")
	w.codec.SetSelected("Compatibility")
	w.add("https://example.org/c")
	w.codec.SetSelected("Automatic")
	restored, _, err := w.store.load()
	if err != nil || len(restored) != 4 {
		t.Fatal("restore queue", err)
	}
	for i, want := range []string{"", "Highest bitrate", "Highest bitrate", "Compatibility"} {
		if w.jobs[i].Codec != want || restored[i].Codec != want {
			t.Errorf("job %d lost format %q before or after restart", i, want)
		}
		if want == "" {
			want = "Automatic"
		}
		for _, j := range []*item{w.jobs[i], restored[i]} {
			if !strings.Contains(j.description(), want) {
				t.Errorf("job %d should show %q, got %q", i, want, j.description())
			}
		}
	}
	if restored[0].Format != "Auto" || restored[1].Format != "Auto" || restored[3].Format != "Auto" {
		t.Fatal("incorrect containers after restart")
	}
	w.jobs[1].Codec = "--exec"
	w.saveQueue()
	if _, _, err := w.store.load(); err == nil {
		t.Fatal("accepted unsafe codec from queue")
	}
}
