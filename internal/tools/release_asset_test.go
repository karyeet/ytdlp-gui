//go:build integration

package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// Run on the build host, including for cross-compiled packages. Never execute
// the downloaded program to identify it. The native tests repeat the check
// after extracting the finished archive.
func TestSignedReleaseAsset(t *testing.T) {
	root, name := os.Getenv("RELEASE_DIR"), os.Getenv("RELEASE_ASSET")
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal("missing release input")
		}
		return b
	}
	list := signedList{read("SHA2-256SUMS"), read("SHA2-256SUMS.sig")}
	sum, stamp := list.verify(releaseKey(), name)
	if stamp != starterTime || sum == "" {
		t.Fatal("invalid yt-dlp release signature or asset")
	}
	actual := sha256.Sum256(read(name))
	if hex.EncodeToString(actual[:]) != sum {
		t.Fatal("yt-dlp release asset checksum mismatch")
	}
}
