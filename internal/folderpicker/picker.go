// Package folderpicker opens the native directory chooser for this platform.
package folderpicker

import (
	"errors"
)

var ErrUnavailable = errors.New("native folder picker unavailable")
