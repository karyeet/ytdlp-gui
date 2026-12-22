package main

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"testing"
)

func TestDownloadWindow(t *testing.T) {
	w := desktop(t)
	if w.list.Visible() || !w.placeholder.Visible() || w.format.Selected != "Auto" {
		t.Fatal("unexpected initial state")
	}
	w.media.SetSelected("Audio")
	if !w.quality.Disabled() || w.format.Selected != "Original" {
		t.Fatal("incorrect audio settings")
	}
	w.media.SetSelected("Video")
	if w.quality.Disabled() || w.format.Selected != "Auto" {
		t.Fatal("incorrect video settings")
	}
	w.jobs = queue{
		{download: download{media: "Video", format: "MP4"}, title: "A walk through the old town", state: completed, cover: sampleCover(0), meta: metadata{"13:24", 1080, 30, "Weekend Walks"}, bytes: 70200000},
		{download: download{media: "Video", format: "MP4"}, title: "Mountain trails in the evening", state: completed, cover: sampleCover(1), meta: metadata{"16:13", 1080, 30, "Field Notes"}, bytes: 87700000},
		{download: download{media: "Audio", format: "MP3"}, title: "Studio session · live mix", state: completed, cover: sampleCover(2), meta: metadata{Duration: "01:36", Uploader: "Room Sessions"}, bytes: 13600000},
		{download: download{media: "Video", format: "MKV"}, title: "Across the northern coast", state: completed, cover: sampleCover(3), meta: metadata{"24:07", 1440, 60, "Field Notes"}, bytes: 204000000},
		{download: download{media: "Video", format: "MP4"}, title: "Sunrise over the foothills", state: active, cover: sampleCover(4), meta: metadata{"07:42", 1080, 30, "Weekend Walks"}, status: "42.1% | 4.2 MiB/s | ETA 00:18"},
	}
	w.entry.SetText("https://example.org/watch?v=foothills")
	w.refresh()
	if !w.list.Visible() || w.placeholder.Visible() || w.count.Text != "5 items" {
		t.Fatal("wrong list state")
	}
	if path := os.Getenv("PREVIEW"); path != "" {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, w.win.Canvas().Capture()); err != nil {
			t.Fatal(err)
		}
	}
	w.filter = "Audio"
	w.refresh()
	if len(w.visible) != 1 || w.visible[0] != w.jobs[2] {
		t.Fatal("wrong filtered list")
	}
}

func TestQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := queue{{state: active, cancel: cancel}, {state: waiting}, {state: waiting}}
	if q.next() != nil {
		t.Fatal("two downloads would run at once")
	}
	q[0].finish(context.Canceled)
	if ctx.Err() == nil || q[0].state != canceled || q.next() != q[1] {
		t.Fatal("queue did not advance")
	}
}

// Hand-drawn landscape fixtures keep screenshot tests independent of external images.
func sampleCover(scene int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 160, 90))
	skies := []color.RGBA{{91, 150, 195, 255}, {151, 94, 129, 255}, {30, 26, 45, 255}, {63, 142, 153, 255}, {222, 120, 75, 255}}
	for x := 0; x < 160; x++ {
		wave := math.Sin(float64(x)/18 + float64(scene))
		for y := 0; y < 90; y++ {
			c := skies[scene]
			c.R += uint8((255 - int(c.R)) * y / 90)
			c.G += uint8((218 - int(c.G)) * y / 90)
			if (x-106)*(x-106)+(y-30)*(y-30) < 125 {
				c = color.RGBA{255, 238, 188, 255}
			}
			if y > 42+int(18*wave)+x%5 {
				c = color.RGBA{69, 76, 99, 255}
			}
			if y > 60-int(13*wave) {
				c = color.RGBA{21, 46, 56, 255}
			}
			if scene == 0 && y > 38+(x/17*31)%35 {
				c = color.RGBA{161, 84, 57, 255}
				if x%17 > 3 && x%17 < 13 && y%16 < 9 {
					c = color.RGBA{255, 204, 130, 255}
				}
			}
			if scene == 2 {
				c = skies[2]
				if x%5 < 3 && math.Abs(float64(y-45)) < 6+24*math.Abs(wave*math.Cos(float64(x)/7)) {
					c = color.RGBA{244, 146, 80, 255}
				}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}
