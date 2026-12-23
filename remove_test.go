package main

import (
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func savedDownload(t *testing.T) *item {
	t.Helper()
	work := t.TempDir()
	src := filepath.Join(work, "concert.mp4")
	if err := os.WriteFile(src, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	j := &item{download: download{folder: t.TempDir(), media: "Video"}, state: completed}
	result, err := publishMedia(work, j.folder, src)
	if err != nil {
		t.Fatal(err)
	}
	j.update(result)
	return j
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	if data, err := os.ReadFile(path); err != nil || string(data) != want {
		t.Fatalf("unexpected file contents %q, error %v", data, err)
	}
}

func removalChoice(w *window) *widget.Check {
	for _, obj := range test.LaidOutObjects(w.win.Canvas().Overlays().Top()) {
		if check, ok := obj.(*widget.Check); ok && check.Visible() {
			return check
		}
	}
	return nil
}

func TestRemoveOnlySelectedDownload(t *testing.T) {
	w := desktop(t)
	a, b := savedDownload(t), savedDownload(t)
	hidden := &item{state: active, download: download{media: "Audio"}}
	w.jobs = queue{a, hidden, b}
	w.filter, w.reverse = "Video", true
	w.refresh()
	r := newRow().(*row)
	w.list.UpdateItem(0, r)
	test.Tap(button(t, r, theme.DeleteIcon().Name()))
	choice := removalChoice(w)
	if choice == nil || choice.Checked {
		t.Fatal("deleting the saved file must be opt-in")
	}
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Remove from queue"))
	if len(w.jobs) != 2 || w.jobs[0] != a || w.jobs[1] != hidden || len(w.visible) != 1 || w.visible[0] != a {
		t.Fatal("removed the wrong row from a filtered, reversed list")
	}
	checkFile(t, b.file, "video")
	checkFile(t, a.file, "video")

	w.list.UpdateItem(0, r)
	test.Tap(button(t, r, theme.DeleteIcon().Name()))
	choice = removalChoice(w)
	test.Tap(choice)
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Cancel"))
	checkFile(t, a.file, "video")
	if len(w.jobs) != 2 {
		t.Fatal("cancel removed the row")
	}
	test.Tap(button(t, r, theme.DeleteIcon().Name()))
	choice = removalChoice(w)
	if choice.Checked {
		t.Fatal("deletion choice was remembered")
	}
	test.Tap(choice)
	test.Tap(choice)
	button(t, w.win.Canvas().Overlays().Top(), "Remove from queue")
	test.Tap(choice)
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Delete file"))
	if _, err := os.Stat(a.file); !os.IsNotExist(err) || len(w.jobs) != 1 || w.jobs[0] != hidden || !w.placeholder.Visible() {
		t.Fatal("deletion did not remove the chosen file and row")
	}
	checkFile(t, b.file, "video")
}

func TestRemoveUnfinished(t *testing.T) {
	w := desktop(t)
	saved := savedDownload(t)
	w.jobs = queue{{state: active}, {state: waiting}, {state: canceled}, {state: failed, file: saved.file}}
	w.refresh()
	r := newRow().(*row)
	for range 3 {
		w.list.UpdateItem(1, r)
		test.Tap(button(t, r, theme.DeleteIcon().Name()))
		if removalChoice(w) != nil {
			t.Fatal("unfinished item offered file deletion")
		}
		test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Remove from queue"))
	}
	if len(w.jobs) != 1 || w.jobs[0].state != active {
		t.Fatal("unfinished queue removal affected the wrong entries")
	}
	checkFile(t, saved.file, "video")
	w.list.UpdateItem(0, r)
	if trash := button(t, r, theme.DeleteIcon().Name()); trash.Visible() && !trash.Disabled() {
		t.Fatal("active download must finish canceling before removal")
	}
}

func TestReplacedFileIsKept(t *testing.T) {
	w := desktop(t)
	j := savedDownload(t)
	w.jobs = queue{j}
	w.refresh()
	r := newRow().(*row)
	w.list.UpdateItem(0, r)
	test.Tap(button(t, r, theme.DeleteIcon().Name()))
	test.Tap(removalChoice(w))
	if err := os.Rename(j.file, j.file+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(j.file, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Delete file"))
	if len(w.jobs) != 1 || w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("failed deletion should explain the problem and keep the row")
	}
	checkFile(t, j.file, "other")
	checkFile(t, j.file+".old", "video")
}

func TestValidateSavedFile(t *testing.T) {
	j := savedDownload(t)
	copy := *j
	copy.folder = t.TempDir()
	if copy.deleteFile() == nil {
		t.Fatal("accepted a path outside the selected folder")
	}
	unverified := &item{download: j.download, file: j.file, state: completed}
	if unverified.deleteFile() == nil {
		t.Fatal("accepted an unverified path")
	}
	if err := os.WriteFile(j.file, []byte("user edits"), 0600); err != nil {
		t.Fatal(err)
	}
	if j.deleteFile() == nil {
		t.Fatal("accepted an edited file")
	}
	checkFile(t, j.file, "user edits")
	if err := os.Remove(j.file); err != nil {
		t.Fatal(err)
	}
	if j.deleteFile() == nil {
		t.Fatal("missing file")
	}
	if err := os.Remove(j.folder); err != nil {
		t.Fatal(err)
	}
	if j.deleteFile() == nil {
		t.Fatal("missing folder")
	}
}

func TestWaitingDownloadStartsDuringConfirmation(t *testing.T) {
	w := desktop(t)
	j := &item{state: waiting, title: "Concert"}
	w.jobs = queue{j}
	w.refresh()
	r := newRow().(*row)
	w.list.UpdateItem(0, r)
	test.Tap(button(t, r, theme.DeleteIcon().Name()))
	j.state = active
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Remove from queue"))
	if len(w.jobs) != 1 || w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("active worker disappeared from the queue")
	}
}

func TestReplacedLinkIsKept(t *testing.T) {
	j := savedDownload(t)
	moved := j.file + ".original"
	if err := os.Rename(j.file, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, j.file); err != nil {
		t.Skip(err)
	}
	if j.deleteFile() == nil {
		t.Fatal("accepted a symlink even though the original file moved")
	}
	checkFile(t, j.file, "video")
	checkFile(t, moved, "video")
}

func TestClearFinishedPreservesFiles(t *testing.T) {
	w := desktop(t)
	j := savedDownload(t)
	w.jobs = queue{j}
	w.refresh()
	test.Tap(button(t, w.win.Content(), "Clear finished"))
	if len(w.jobs) != 0 || len(w.visible) != 0 {
		t.Fatal("completed row still present")
	}
	checkFile(t, j.file, "video")
}
