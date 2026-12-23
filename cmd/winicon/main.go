// Command winicon renders the app SVG into a multi-resolution ICO for windres.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"os"

	"github.com/fyne-io/oksvg"
	"github.com/srwiley/rasterx"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	icon, err := oksvg.ReadIconStream(os.Stdin)
	check(err)

	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	var directory, images bytes.Buffer
	check(binary.Write(&directory, binary.LittleEndian, [3]uint16{0, 1, uint16(len(sizes))}))
	// Each 16-byte directory entry points past the header and all entries.
	start := directory.Len() + 16*len(sizes)
	for _, size := range sizes {
		img := image.NewRGBA(image.Rect(0, 0, size, size))
		icon.SetTarget(0, 0, float64(size), float64(size))
		scanner := rasterx.NewScannerGV(size, size, img, img.Bounds())
		icon.Draw(rasterx.NewDasher(size, size, scanner), 1)

		offset := images.Len()
		check(png.Encode(&images, img))
		// ICO uses zero for 256px, one color plane and 32 bits per pixel.
		directory.Write([]byte{byte(size), byte(size), 0, 0, 1, 0, 32, 0})
		check(binary.Write(&directory, binary.LittleEndian, [2]uint32{
			uint32(images.Len() - offset), uint32(start + offset),
		}))
	}
	_, err = directory.WriteTo(os.Stdout)
	check(err)
	_, err = images.WriteTo(os.Stdout)
	check(err)
}
