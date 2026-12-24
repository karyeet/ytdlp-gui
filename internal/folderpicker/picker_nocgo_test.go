//go:build !cgo && (windows || darwin)

package folderpicker

import (
	"testing"
)

func TestPickerWithoutNativeBridge(t *testing.T) {
	if _, err := Choose(nil, t.TempDir()); err == nil {
		t.Fatal("unavailable native picker must request fallback")
	}
}
