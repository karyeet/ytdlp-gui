package main

import (
	"fyne.io/fyne/v2/app"

	"github.com/karyeet/ytdlp-gui/internal/desktop"
)

// Release builds inject the version, GitHub repository and tool hashes with -ldflags.
var (
	version        = "dev"
	repository     = desktop.DefaultRepository
	packagedHashes string
	newApplication = app.NewWithID
)

func main() {
	desktop.Run(newApplication, version, repository, packagedHashes)
}
