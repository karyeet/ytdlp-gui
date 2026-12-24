package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsIcon(t *testing.T) {
	src, err := os.Open("../../internal/desktop/icon.svg")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	path := filepath.Join(t.TempDir(), "app.ico")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	runGenerator(t, src, out)
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	if len(data) < 6+16*len(sizes) || !bytes.Equal(data[:6], []byte{0, 0, 1, 0, byte(len(sizes)), 0}) {
		t.Fatal("invalid icon directory")
	}
	for i, size := range sizes {
		entry := data[6+16*i:][:16]
		if entry[0] != byte(size) || entry[1] != byte(size) || entry[6] != 32 {
			t.Fatalf("invalid %dpx directory entry", size)
		}
		length := binary.LittleEndian.Uint32(entry[8:])
		offset := binary.LittleEndian.Uint32(entry[12:])
		img, err := png.Decode(bytes.NewReader(data[offset : offset+length]))
		if err != nil || img.Bounds() != image.Rect(0, 0, size, size) {
			t.Fatalf("invalid %dpx image: %v", size, err)
		}
		_, _, _, alpha := img.At(0, 0).RGBA()
		if alpha != 0 || img.At(size/4, size/4) != (color.NRGBA{9, 126, 71, 255}) {
			t.Fatalf("%dpx icon missing rounded green background", size)
		}
		if r, g, b, _ := img.At(size/2, size/2).RGBA(); r < 0xe000 || g < 0xe000 || b < 0xe000 {
			t.Fatalf("%dpx icon missing white arrow", size)
		}
	}
}

func runGenerator(t *testing.T, in, out *os.File) {
	t.Helper()
	stdin, stdout := os.Stdin, os.Stdout
	defer func() { os.Stdin, os.Stdout = stdin, stdout }()
	os.Stdin, os.Stdout = in, out
	main()
}

func TestInvalidSVG(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "*.svg")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString("<svg"); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("accepted malformed SVG")
		}
	}()
	runGenerator(t, file, file)
}
