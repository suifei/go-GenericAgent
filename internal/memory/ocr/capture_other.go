//go:build !windows

package ocr

import (
	"fmt"
	"image"
)

// captureWindow is not supported on non-Windows platforms.
func captureWindow(_ uintptr) (image.Image, error) {
	return nil, fmt.Errorf("captureWindow is only supported on Windows")
}
