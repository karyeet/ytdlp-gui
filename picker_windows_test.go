//go:build cgo && integration

package main

import (
	"os"
	"testing"
	"time"

	"fyne.io/fyne/v2/driver"
	"golang.org/x/sys/windows"
)

// Exercise the real Windows dialog on the native runner. Send commands
// only to a visible dialog owned by this test executable.
func TestWindowsFolderPicker(t *testing.T) {
	start := t.TempDir()
	parent := driver.WindowsWindowContext{}
	if _, err := nativeFolder(parent, "bad\x00path"); err == nil {
		t.Fatal("invalid path accepted")
	}
	if _, err := nativeFolder(nil, start); err == nil {
		t.Fatal("missing owner context accepted")
	}

	for _, action := range []uintptr{2, 1} { // IDCANCEL, IDOK
		result := make(chan string, 1)
		go func() {
			path, err := nativeFolder(parent, start)
			if err != nil {
				t.Error(err)
			}
			result <- path
		}()
		select {
		case path := <-result:
			t.Fatal("picker returned before interaction", path)
		case <-time.After(350 * time.Millisecond):
		}
		post := windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")
		callback := windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
			var pid uint32
			windows.GetWindowThreadProcessId(hwnd, &pid)
			if int(pid) == os.Getpid() && windows.IsWindowVisible(hwnd) {
				var class [64]uint16
				windows.GetClassName(hwnd, &class[0], int32(len(class)))
				if windows.UTF16ToString(class[:]) == "#32770" {
					post.Call(uintptr(hwnd), 0x0111, action, 0) // WM_COMMAND
				}
			}
			return 1
		})
		var path string
		timeout := time.After(25 * time.Second)
	wait:
		for {
			select {
			case path = <-result:
				break wait
			case <-timeout:
				t.Fatal("native folder dialog did not close")
			case <-time.After(250 * time.Millisecond):
				windows.EnumWindows(callback, nil)
			}
		}
		if action == 2 && path != "" {
			t.Fatal("cancel selected a folder")
		}
		if action == 1 {
			first, err := os.Stat(start)
			selected, openErr := os.Stat(path)
			if err != nil || openErr != nil || !os.SameFile(first, selected) {
				t.Fatalf("expected initial folder %q, got %q", start, path)
			}
		}
	}
}
