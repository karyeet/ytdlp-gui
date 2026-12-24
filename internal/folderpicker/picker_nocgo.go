//go:build !cgo && (windows || darwin)

package folderpicker

func Choose(any, string) (string, error) { return "", ErrUnavailable }
