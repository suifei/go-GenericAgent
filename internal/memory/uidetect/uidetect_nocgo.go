//go:build !cgo

// This file implements no-op stubs for uidetect when CGO_ENABLED=0.
// Types, errors, and DefaultModel are in common.go.
package uidetect

import (
	"fmt"
	"image"
)

// InitRuntime is a no-op stub when CGo is disabled.
func InitRuntime(_ string) error { return ErrCGORequired }

// DestroyRuntime is a no-op stub.
func DestroyRuntime() {}

// DetectUIElements returns ErrCGORequired when CGo is not available.
func DetectUIElements(_, _ string, _ float32) ([]Detection, error) {
	return nil, ErrCGORequired
}

func visualize(_ string, _ []Detection, _ []OcrText, outputPath string) (image.Image, error) {
	if outputPath == "" {
		return nil, fmt.Errorf("no output path")
	}
	return nil, fmt.Errorf("visualize: CGo disabled")
}

// RunCLI returns ErrCGORequired.
func RunCLI(_, _, _ string, _ float32) error { return ErrCGORequired }
