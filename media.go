package main

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type metadata struct {
	Duration string  `json:"duration_string"`
	Height   int     `json:"height"`
	FPS      float64 `json:"fps"`
	Uploader string  `json:"uploader"`
}

func (j *item) description() string {
	fields := []string{}
	if j.meta.Duration != "" {
		fields = append(fields, j.meta.Duration)
	}
	if j.bytes > 0 {
		fields = append(fields, fmt.Sprintf("%.1f MB", float64(j.bytes)/1e6))
	}
	format := j.format
	if ext := filepath.Ext(j.file); ext != "" {
		format = strings.ToUpper(ext[1:])
	}
	fields = append(fields, format)
	if j.media == "Video" {
		quality := j.quality
		if j.meta.Height > 0 {
			quality = fmt.Sprintf("%dp", j.meta.Height)
		}
		fields = append(fields, quality)
		if j.meta.FPS > 0 {
			fields = append(fields, fmt.Sprintf("%.0f fps", j.meta.FPS))
		}
	}
	if j.meta.Uploader != "" {
		fields = append(fields, j.meta.Uploader)
	}
	if j.state != completed {
		fields = append(fields, j.status)
	}
	return strings.Join(fields, "  ·  ")
}

// Only keep a small, centered 16:9 crop. Artwork is optional.
func loadCover(dir string) image.Image {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "cover.") || !entry.Type().IsRegular() {
			continue
		}
		return decodeCover(filepath.Join(dir, entry.Name()))
	}
	return nil
}

func decodeCover(path string) image.Image {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	config, _, err := image.DecodeConfig(f)
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 8192 || config.Height > 8192 || config.Width*config.Height > 16000000 {
		return nil
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	crop := src.Bounds()
	if crop.Dx()*9 > crop.Dy()*16 {
		dx := (crop.Dx() - crop.Dy()*16/9) / 2
		crop.Min.X += dx
		crop.Max.X -= dx
	} else {
		dy := (crop.Dy() - crop.Dx()*9/16) / 2
		crop.Min.Y += dy
		crop.Max.Y -= dy
	}
	thumb := image.NewRGBA(image.Rect(0, 0, 160, 90))
	draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), src, crop, draw.Src, nil)
	return thumb
}
