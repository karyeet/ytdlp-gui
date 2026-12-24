package main

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestMainEntryPoint(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(name, root)
	}
	a := test.NewApp()
	defer a.Quit()
	saved := newApplication
	defer func() { newApplication = saved }()
	newApplication = func(id string) fyne.App {
		if id != "com.github.karyeet.ytdlp-gui" {
			t.Errorf("wrong preferences ID: %q", id)
		}
		return a
	}
	before := len(a.Driver().AllWindows())
	main()
	if len(a.Driver().AllWindows()) != before+1 {
		t.Error("entry point did not open the download window")
	}
}
