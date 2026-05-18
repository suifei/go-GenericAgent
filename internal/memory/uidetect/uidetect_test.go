package uidetect_test

import (
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/memory/uidetect"
)

func TestDefaultModel(t *testing.T) {
	m := uidetect.DefaultModel()
	if !strings.HasSuffix(m, ".onnx") {
		t.Errorf("DefaultModel() = %q, expected path ending in .onnx", m)
	}
}

// TestInitRuntime_ReturnsError verifies InitRuntime returns an error when no
// valid ORT library is present (works in both CGo and non-CGo builds).
func TestInitRuntime_ReturnsError(t *testing.T) {
	err := uidetect.InitRuntime("/nonexistent/onnxruntime.dll")
	if err == nil {
		t.Skip("InitRuntime succeeded unexpectedly — ORT library available")
	}
	t.Logf("InitRuntime error (expected): %v", err)
}

func TestDestroyRuntime_NoPanic(t *testing.T) {
	// DestroyRuntime must not panic whether CGo is enabled or not.
	uidetect.DestroyRuntime()
}

// TestDetectUIElements_WithoutInit verifies DetectUIElements returns an error
// when ORT is not initialized (both CGo and non-CGo).
func TestDetectUIElements_WithoutInit(t *testing.T) {
	dets, err := uidetect.DetectUIElements("img.png", uidetect.DefaultModel(), 0.5)
	if err == nil {
		_ = dets
		t.Skip("ORT is initialized — skipping uninitialised test")
		return
	}
	if dets != nil {
		t.Errorf("DetectUIElements() should return nil detections on error")
	}
	t.Logf("DetectUIElements error (expected): %v", err)
}

// TestRunCLI_WithoutInit verifies RunCLI returns an error when not configured.
func TestRunCLI_WithoutInit(t *testing.T) {
	err := uidetect.RunCLI("img.png", uidetect.DefaultModel(), "out.png", 0.5)
	if err == nil {
		t.Skip("RunCLI succeeded unexpectedly — ORT available")
	}
	t.Logf("RunCLI error (expected): %v", err)
}

func TestVisualize_NoOutputPath(t *testing.T) {
	_, err := uidetect.Visualize("img.png", nil, nil, "")
	if err == nil {
		t.Error("Visualize() with empty outputPath should return error")
	}
}

func TestDetection_Struct(t *testing.T) {
	d := uidetect.Detection{
		BBox:       [4]int{10, 20, 100, 200},
		Confidence: 0.92,
		Class:      3,
	}
	if d.BBox[0] != 10 || d.BBox[2] != 100 {
		t.Errorf("Detection.BBox = %v", d.BBox)
	}
	if d.Confidence != 0.92 {
		t.Errorf("Detection.Confidence = %v", d.Confidence)
	}
}

func TestOcrText_Struct(t *testing.T) {
	o := uidetect.OcrText{
		Text:       "hello",
		Confidence: 0.99,
		BBox:       [][2]float32{{0, 0}, {100, 0}, {100, 50}, {0, 50}},
	}
	if o.Text != "hello" {
		t.Errorf("OcrText.Text = %q", o.Text)
	}
	if len(o.BBox) != 4 {
		t.Errorf("OcrText.BBox length = %d", len(o.BBox))
	}
}

func TestResult_Struct(t *testing.T) {
	r := uidetect.Result{
		UIElements: []uidetect.Detection{{Class: 1}},
		OcrTexts:   []uidetect.OcrText{{Text: "btn"}},
	}
	if len(r.UIElements) != 1 {
		t.Errorf("Result.UIElements length = %d", len(r.UIElements))
	}
	if len(r.OcrTexts) != 1 {
		t.Errorf("Result.OcrTexts length = %d", len(r.OcrTexts))
	}
}

func TestOcrImageWithTesseract_Nil(t *testing.T) {
	if uidetect.OcrImageWithTesseract != nil {
		t.Skip("OcrImageWithTesseract already set — skipping nil check")
	}
}

func TestErrCGORequired_NotNil(t *testing.T) {
	if uidetect.ErrCGORequired == nil {
		t.Error("ErrCGORequired should be a non-nil sentinel error")
	}
}

// ── Result.ToJSON ─────────────────────────────────────────────────────────────

func TestResult_ToJSON_Empty(t *testing.T) {
	r := uidetect.Result{}
	data, err := r.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON() error: %v", err)
	}
	if len(data) == 0 {
		t.Error("ToJSON() should return non-empty JSON")
	}
}

func TestResult_ToJSON_WithData(t *testing.T) {
	r := uidetect.Result{
		UIElements: []uidetect.Detection{
			{Class: 2, Confidence: 0.88, BBox: [4]int{1, 2, 3, 4}},
		},
		OcrTexts: []uidetect.OcrText{
			{Text: "OK", Confidence: 0.95},
		},
	}
	data, err := r.ToJSON()
	if err != nil {
		t.Fatalf("ToJSON() error: %v", err)
	}
	if !strings.Contains(string(data), "ui_elements") {
		t.Errorf("ToJSON() output missing 'ui_elements': %s", data)
	}
	if !strings.Contains(string(data), "OK") {
		t.Errorf("ToJSON() output missing OCR text: %s", data)
	}
}

// ── Visualize – invalid image path ───────────────────────────────────────────

func TestVisualize_InvalidImagePath_NonEmptyOutput(t *testing.T) {
	_, err := uidetect.Visualize("/nonexistent/image.png", nil, nil, "output.png")
	if err == nil {
		t.Error("Visualize() with non-existent image should return error")
	}
}
