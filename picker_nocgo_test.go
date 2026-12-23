//go:build !cgo && (windows || darwin)

package main

import "testing"

func TestPickerWithoutNativeBridge(t *testing.T) {
	if _, err := pickNativeFolder(nil, t.TempDir()); err == nil {
		t.Fatal("unavailable native picker must request fallback")
	}
}
