//go:build !cgo && (windows || darwin)

package main

func nativeFolder(any, string) (string, error) { return "", pickerUnavailable }
