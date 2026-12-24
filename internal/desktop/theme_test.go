package desktop

import (
	"image/color"
	"math"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

func TestDarkThemeContrast(t *testing.T) {
	palette := greenTheme{theme.DarkTheme()}
	for _, pair := range []struct {
		label         string
		text, surface fyne.ThemeColorName
	}{
		{"toolbar and download details", theme.ColorNameDisabled, theme.ColorNameInputBackground},
		{"item count", theme.ColorNameDisabled, theme.ColorNameBackground},
		{"Paste Link", theme.ColorNameForegroundOnPrimary, theme.ColorNamePrimary},
	} {
		a := luminance(palette.Color(pair.text, theme.VariantDark))
		b := luminance(palette.Color(pair.surface, theme.VariantDark))
		contrast := (max(a, b) + 0.05) / (min(a, b) + 0.05)
		if contrast < 4.5 {
			t.Errorf("%s contrast %.2f:1, want at least 4.5:1", pair.label, contrast)
		}
	}
}

func luminance(c color.Color) float64 {
	linear := func(v uint32) float64 {
		s := float64(v) / 65535
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	r, g, b, _ := c.RGBA()
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}
