package desktop

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

type greenTheme struct{ fyne.Theme }

func (t greenTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNamePrimary || name == theme.ColorNameSuccess {
		if variant == theme.VariantDark {
			return color.NRGBA{100, 217, 153, 255}
		}
		return color.NRGBA{37, 128, 5, 255}
	}
	if variant == theme.VariantDark {
		switch name {
		case theme.ColorNameDisabled:
			// Fyne also uses this color for low-importance labels and progress.
			return color.NRGBA{177, 182, 190, 255}
		case theme.ColorNameForegroundOnPrimary:
			return color.NRGBA{15, 45, 30, 255}
		}
	} else {
		switch name {
		case theme.ColorNameBackground:
			return color.NRGBA{246, 246, 247, 255}
		case theme.ColorNameInputBackground, theme.ColorNameButton:
			return color.White
		case theme.ColorNameForeground:
			return color.NRGBA{45, 48, 53, 255}
		case theme.ColorNamePlaceHolder, theme.ColorNameDisabled:
			return color.NRGBA{103, 106, 112, 255}
		case theme.ColorNameSeparator, theme.ColorNameInputBorder:
			return color.NRGBA{224, 226, 229, 255}
		}
	}
	return t.Theme.Color(name, variant)
}

func (t greenTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNameInnerPadding:
		return 6
	case theme.SizeNameInlineIcon:
		return 17
	case theme.SizeNameText:
		return 13
	case theme.SizeNameCaptionText:
		return 12
	case theme.SizeNameInputRadius, theme.SizeNameButtonRadius:
		return 2
	}
	return t.Theme.Size(name)
}
