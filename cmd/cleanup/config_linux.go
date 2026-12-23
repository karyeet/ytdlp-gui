package main

import "os"

const assetSuffix = ""

func configDir() string {
	dir, _ := os.UserConfigDir()
	return dir
}
