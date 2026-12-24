package desktop

import (
	"os"
	"testing"
)

func TestInvalidFileHandle(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "closed")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if platformID(f, nil) != "" {
		t.Fatal("identified closed handle")
	}
}
