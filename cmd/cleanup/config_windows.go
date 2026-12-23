package main

import (
	"os"
	"path/filepath"
)

const assetSuffix = ".zip"

func configDir() string {
	// Fyne uses the profile directly, even with a redirected APPDATA.
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "AppData", "Roaming")
}
