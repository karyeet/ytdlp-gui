//go:build linux || darwin

package desktop

import (
	"net/url"

	"fyne.io/fyne/v2"
)

func openDirectory(app fyne.App, path string) error {
	return app.OpenURL(&url.URL{Scheme: "file", Path: path})
}
