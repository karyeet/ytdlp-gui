package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func savedDownload(t *testing.T) *item {
	t.Helper()
	return savedDownloadIn(t, t.TempDir())
}

func savedDownloadIn(t *testing.T, folder string) *item {
	t.Helper()
	work := t.TempDir()
	src := filepath.Join(work, "concert.mp4")
	if err := os.WriteFile(src, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	j := &item{download: download{Folder: folder, Media: "Video"}, state: completed}
	result, err := publishMedia(work, j.Folder, src)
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
	hidden := &item{state: active, download: download{Media: "Audio"}}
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
	copy.Folder = t.TempDir()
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
	if err := os.Remove(j.Folder); err != nil {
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

// Exercise the real list buttons and dialog, with distinguishable files side by
// side. The same media title can be shared by every row.
func TestDeleteNumberedDownload(t *testing.T) {
	for _, mode := range []string{"live", "restored", "portable"} {
		t.Run(mode, func(t *testing.T) {
			w := desktop(t)
			root := t.TempDir()
			if mode == "portable" {
				old := portableRoot
				portableRoot = root
				t.Cleanup(func() { portableRoot = old })
			}
			w.store = openTestQueue(t, root)
			title := "Concert"
			if mode == "portable" {
				title = strings.Repeat("Concert_", 16)
			}
			stem := title + " [42]"
			work := t.TempDir()
			src := filepath.Join(work, stem+".mp4")
			for _, content := range []string{"original", "first copy", "second copy"} {
				if err := os.WriteFile(src, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
				p, err := publishMedia(work, root, src)
				if err != nil {
					t.Fatal(err)
				}
				j := &item{id: newID(), state: completed, title: title,
					download: download{Link: "https://example.org/watch", Folder: root, Media: "Video", Quality: "Best", Format: "MP4"}}
				j.update(p)
				w.jobs = append(w.jobs, j)
			}
			w.saveQueue()
			if mode != "live" {
				w.jobs = nil
				w.restoreQueue()
			}
			if len(w.jobs) != 3 {
				t.Fatal("missing downloads")
			}
			rows := make(map[int]*row)
			update := w.list.UpdateItem
			w.list.UpdateItem = func(id int, obj fyne.CanvasObject) {
				update(id, obj)
				rows[id] = obj.(*row)
			}
			w.filter, w.reverse = "Finished", true
			w.refresh()
			for index, name := range []string{stem + "-2.mp4", stem + "-1.mp4", stem + ".mp4"} {
				if w.visible[index].file != filepath.Join(root, name) {
					t.Fatalf("wrong path at index %d: %s", index, w.visible[index].file)
				}
				if rows[index].Size().Height < rows[index].MinSize().Height {
					t.Errorf("clipped filename at row %d", index)
				}
				if rows[index].title.Text != name {
					t.Errorf("row %d displays %q, want saved name %q", index, rows[index].title.Text, name)
				}
			}
			if !strings.Contains(test.RenderToMarkup(w.win.Canvas()), "-1.mp4") {
				t.Error("numbered filename is indistinguishable from original")
			}
			w.search.SetText("-1.mp4")
			if len(w.visible) != 1 || w.visible[0] != w.jobs[1] {
				t.Fatal("cannot locate exact copy by filename")
			}
			target := stem + "-1.mp4"
			test.Tap(rows[0].remove)
			choice := removalChoice(w)
			if choice == nil || choice.Checked {
				t.Fatal("expected opt-in file deletion")
			}
			found := false
			for _, obj := range test.LaidOutObjects(w.win.Canvas().Overlays().Top()) {
				if label, ok := obj.(*widget.Label); ok && label.Text == target && label.Visible() && label.Size().Height >= label.MinSize().Height {
					found = true
				}
			}
			if !found {
				t.Error("confirmation lacks a separate, visible filename")
			}
			test.Tap(choice)
			// Rebind the visible row before the dialog callback runs.
			w.search.SetText("")
			w.reverse = false
			w.refresh()
			test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Delete file"))
			checkFile(t, filepath.Join(root, stem+".mp4"), "original")
			checkFile(t, filepath.Join(root, stem+"-2.mp4"), "second copy")
			if _, err := os.Stat(filepath.Join(root, target)); !os.IsNotExist(err) {
				t.Fatal("numbered file was not deleted", err)
			}
			jobs, _, err := w.store.load()
			if err != nil || len(jobs) != 2 || jobs[0].file != filepath.Join(root, stem+".mp4") ||
				jobs[1].file != filepath.Join(root, stem+"-2.mp4") {
				t.Fatal("incorrect saved queue after deletion", err)
			}
		})
	}
}

func TestDeleteConfirmationCannotChangeTarget(t *testing.T) {
	w := desktop(t)
	other := savedDownload(t)
	j := savedDownloadIn(t, other.Folder)
	numbered := filepath.Join(other.Folder, "concert-1.mp4")
	w.jobs = queue{j}
	w.refresh()
	w.confirmRemove(j)
	test.Tap(removalChoice(w))
	j.file, j.saved = other.file, other.saved
	test.Tap(button(t, w.win.Canvas().Overlays().Top(), "Delete file"))
	checkFile(t, other.file, "video")
	checkFile(t, numbered, "video")
	if len(w.jobs) != 1 || w.win.Canvas().Overlays().Top() == nil {
		t.Fatal("must abort and warn if the deletion target changed")
	}
}
