// Package uidetect provides UI element detection using a YOLO ONNX model.
// Mirrors genericagent/memory/ui_detect.py.
//
// Build modes:
//
//   - CGO_ENABLED=0 (default): compiles as stubs; all detection functions
//     return ErrCGORequired.
//
//   - CGO_ENABLED=1 with ORT library: full YOLO inference via ONNX Runtime.
//     Requires GCC (MinGW-w64 on Windows) and the ONNX Runtime shared library.
//     Build with: go build -tags cgo ./...
//
// ONNX Runtime setup (Windows):
//
//	Download: https://github.com/microsoft/onnxruntime/releases
//	  File: onnxruntime-win-x64-<version>.zip
//	  Extract to e.g. C:\onnxruntime\onnxruntime-win-x64-1.21.0\
//	Set env vars:
//	  ORT_LIB_LOCATION = C:\onnxruntime\onnxruntime-win-x64-1.21.0\lib
//	  CGO_CFLAGS       = -IC:\onnxruntime\onnxruntime-win-x64-1.21.0\include
//	  CGO_LDFLAGS      = -LC:\onnxruntime\onnxruntime-win-x64-1.21.0\lib -lonnxruntime
//	  PATH             += C:\msys64\mingw64\bin  (MinGW-w64 GCC)
package uidetect

import (
	"encoding/json"
	"errors"
	"image"
	"sort"
)

// Detection holds one detected UI element.
type Detection struct {
	BBox       [4]int
	Confidence float32
	Class      int
}

// OcrText holds one OCR text region (returned by external OCR adapter).
type OcrText struct {
	Text       string
	BBox       [][2]float32
	Confidence float64
}

// Result bundles detections and optional OCR results.
type Result struct {
	UIElements []Detection `json:"ui_elements"`
	OcrTexts   []OcrText   `json:"ocr_texts,omitempty"`
}

// OcrImageWithTesseract is an optional external OCR adapter.
// Set before calling any detection function that performs OCR.
var OcrImageWithTesseract func(imagePath string) ([]OcrText, error)

// ErrCGORequired is returned by detection functions when CGo is disabled.
// It is defined in both CGo and non-CGo builds so tests can always reference it.
var ErrCGORequired = errors.New(
	"uidetect: CGO is disabled — rebuild with CGO_ENABLED=1 and ONNX Runtime\n" +
		"  See package doc for setup instructions")

// DefaultModel returns the expected ONNX model path.
func DefaultModel() string { return "temp/weights/icon_detect/model.onnx" }

// Visualize is the common entry point — actual implementation in uidetect.go (cgo)
// or uidetect_nocgo.go (!cgo).
func Visualize(imagePath string, dets []Detection, ocr []OcrText, outputPath string) (image.Image, error) {
	return visualize(imagePath, dets, ocr, outputPath)
}

// ToJSON serialises a Result to indented JSON.
func (r Result) ToJSON() ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}

// nms performs non-maximum suppression. Returns indices to keep.
func nms(boxes [][4]float32, scores []float32, iouThresh float32) []int {
	n := len(boxes)
	indices := make([]int, n)
	for i := range indices {
		indices[i] = i
	}
	sort.Slice(indices, func(a, b int) bool {
		return scores[indices[a]] > scores[indices[b]]
	})
	kept := make([]int, 0, n)
	suppressed := make([]bool, n)
	for _, i := range indices {
		if suppressed[i] {
			continue
		}
		kept = append(kept, i)
		for _, j := range indices {
			if suppressed[j] || j == i {
				continue
			}
			if iou(boxes[i], boxes[j]) > iouThresh {
				suppressed[j] = true
			}
		}
	}
	return kept
}

func iou(a, b [4]float32) float32 {
	ix1 := max32(a[0], b[0])
	iy1 := max32(a[1], b[1])
	ix2 := min32(a[2], b[2])
	iy2 := min32(a[3], b[3])
	if ix2 <= ix1 || iy2 <= iy1 {
		return 0
	}
	inter := (ix2 - ix1) * (iy2 - iy1)
	aArea := (a[2] - a[0]) * (a[3] - a[1])
	bArea := (b[2] - b[0]) * (b[3] - b[1])
	return inter / (aArea + bArea - inter)
}

func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
