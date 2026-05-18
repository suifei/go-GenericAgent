// Package ocr provides screen and window OCR using Tesseract.
// Mirrors genericagent/memory/ocr_utils.py.
//
// # Requirements
//
// Tesseract OCR must be installed:
//
//	Windows: winget install UB-Mannheim.TesseractOCR
//	         (or https://github.com/UB-Mannheim/tesseract/wiki)
//	Linux:   apt-get install tesseract-ocr tesseract-ocr-chi-sim
//	macOS:   brew install tesseract tesseract-lang
//
// For Chinese recognition install the chi_sim language pack.
// Set TESSDATA_PREFIX env var if tessdata is not in the default location.
//
// # Usage
//
//	result, err := ocr.OcrScreen(nil, "")   // full screen
//	result, err := ocr.OcrWindow(hwnd, "")  // specific window (Windows only)
//	result, err := ocr.OcrImage("path.png", "")
package ocr

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/kbinani/screenshot"
)

// Lang selects the Tesseract language string.
// Default (empty string) uses "chi_sim+eng".
const DefaultLang = "chi_sim+eng"

// BBox is an axis-aligned bounding box.
type BBox struct {
	Left, Top, Width, Height int
}

// WordDetail holds per-word OCR result.
type WordDetail struct {
	BBox BBox
	Text string
	Conf float64
}

// OcrResult is returned by all OCR functions.
type OcrResult struct {
	Text    string       // full text (newline-separated lines)
	Lines   []string     // individual lines
	Details []WordDetail // word-level bounding boxes + confidence
}

// ─── tesseract runner ─────────────────────────────────────────────────────────

// tess runs tesseract on imagePath and returns the TSV output.
// If tessPath is empty, "tesseract" is used (must be in PATH).
func tess(imagePath, lang string) ([]byte, error) {
	if lang == "" {
		lang = DefaultLang
	}
	// `tesseract <input> stdout -l <lang> tsv`
	cmd := exec.Command("tesseract", imagePath, "stdout", "-l", lang, "tsv")
	out, err := cmd.Output()
	if err != nil {
		// Retry with eng only (in case chi_sim is not installed)
		cmd2 := exec.Command("tesseract", imagePath, "stdout", "-l", "eng", "tsv")
		out2, err2 := cmd2.Output()
		if err2 != nil {
			return nil, fmt.Errorf("tesseract: %w (stderr: %s)", err, extractStderr(err))
		}
		return out2, nil
	}
	return out, nil
}

func extractStderr(err error) string {
	var ee *exec.ExitError
	if ok := isExitError(err, &ee); ok {
		return string(ee.Stderr)
	}
	return err.Error()
}

func isExitError(err error, out **exec.ExitError) bool {
	ee, ok := err.(*exec.ExitError)
	if ok && out != nil {
		*out = ee
	}
	return ok
}

// parseTSV parses tesseract TSV output into OcrResult.
// TSV columns: level page_num block_num par_num line_num word_num left top width height conf text
func parseTSV(tsv []byte) OcrResult {
	r := csv.NewReader(bytes.NewReader(tsv))
	r.Comma = '\t'
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	records, _ := r.ReadAll()

	var details []WordDetail
	lineTexts := make(map[string][]string) // "page_block_par_line" → words

	for _, rec := range records[1:] { // skip header
		if len(rec) < 12 {
			continue
		}
		level, _ := strconv.Atoi(strings.TrimSpace(rec[0]))
		if level != 5 { // word level
			continue
		}
		conf, _ := strconv.ParseFloat(strings.TrimSpace(rec[10]), 64)
		text := strings.TrimSpace(rec[11])
		if text == "" || conf < 0 {
			continue
		}
		left, _ := strconv.Atoi(strings.TrimSpace(rec[6]))
		top, _ := strconv.Atoi(strings.TrimSpace(rec[7]))
		width, _ := strconv.Atoi(strings.TrimSpace(rec[8]))
		height, _ := strconv.Atoi(strings.TrimSpace(rec[9]))

		details = append(details, WordDetail{
			BBox: BBox{left, top, width, height},
			Text: text,
			Conf: conf,
		})
		// Build line key (page, block, par, line)
		lineKey := strings.Join(rec[1:5], "_")
		lineTexts[lineKey] = append(lineTexts[lineKey], text)
	}

	// Reconstruct lines preserving order (keys are "p_b_par_l" as integers)
	// Use a simple ordered approach
	var lines []string
	seen := make(map[string]bool)
	for _, rec := range records[1:] {
		if len(rec) < 5 {
			continue
		}
		level, _ := strconv.Atoi(strings.TrimSpace(rec[0]))
		if level != 5 {
			continue
		}
		lineKey := strings.Join(rec[1:5], "_")
		if seen[lineKey] {
			continue
		}
		seen[lineKey] = true
		words := lineTexts[lineKey]
		if len(words) > 0 {
			lines = append(lines, stripCJKSpaces(strings.Join(words, " ")))
		}
	}

	text := stripCJKSpaces(strings.Join(lines, "\n"))
	return OcrResult{
		Text:    text,
		Lines:   lines,
		Details: details,
	}
}

func stripCJKSpaces(s string) string {
	// Remove spaces between CJK characters (mirrors Python _strip_cjk_spaces)
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if r == ' ' && i > 0 && i < len(runes)-1 &&
			isCJK(runes[i-1]) && isCJK(runes[i+1]) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isCJK(r rune) bool {
	return r >= 0x4e00 && r <= 0x9fff
}

// ─── saveImageToTemp writes img as PNG to a temp file and returns the path ───

func saveImageToPNG(img image.Image) (string, func(), error) {
	f, err := os.CreateTemp("", "ocr_*.png")
	if err != nil {
		return "", nil, err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", nil, err
	}
	f.Close()
	return f.Name(), func() { os.Remove(f.Name()) }, nil
}

// ─── Public API ───────────────────────────────────────────────────────────────

// OcrImage runs OCR on an image file or a png/jpg file path.
// lang is passed to tesseract (e.g. "chi_sim+eng"); empty uses DefaultLang.
func OcrImage(imagePath, lang string) (OcrResult, error) {
	tsv, err := tess(imagePath, lang)
	if err != nil {
		return OcrResult{}, err
	}
	return parseTSV(tsv), nil
}

// OcrImageData runs OCR on an in-memory image.
func OcrImageData(img image.Image, lang string) (OcrResult, error) {
	path, cleanup, err := saveImageToPNG(img)
	if err != nil {
		return OcrResult{}, err
	}
	defer cleanup()
	return OcrImage(path, lang)
}

// BBoxRect is an optional screen region. Nil captures the full display.
type BBoxRect struct {
	X1, Y1, X2, Y2 int
}

// OcrScreen captures the screen (or a region) and runs OCR.
// bbox is optional; nil = full primary display.
func OcrScreen(bbox *BBoxRect, lang string) (OcrResult, error) {
	var img image.Image
	var err error
	if bbox == nil {
		bounds := screenshot.GetDisplayBounds(0)
		img, err = screenshot.CaptureRect(bounds)
	} else {
		r := image.Rect(bbox.X1, bbox.Y1, bbox.X2, bbox.Y2)
		img, err = screenshot.CaptureRect(r)
	}
	if err != nil {
		return OcrResult{}, fmt.Errorf("screenshot: %w", err)
	}
	return OcrImageData(img, lang)
}

// OcrWindow captures a window by handle and runs OCR.
// hwnd is the Win32 window handle (HWND as uintptr).
// Only works on Windows. Returns an error on other platforms.
func OcrWindow(hwnd uintptr, lang string) (OcrResult, error) {
	img, err := captureWindow(hwnd)
	if err != nil {
		return OcrResult{}, fmt.Errorf("captureWindow: %w", err)
	}
	return OcrImageData(img, lang)
}

// TesseractInstalled returns true if tesseract is in PATH and runnable.
func TesseractInstalled() bool {
	cmd := exec.Command("tesseract", "--version")
	return cmd.Run() == nil
}

// TesseractVersion returns the installed tesseract version string.
func TesseractVersion() string {
	out, err := exec.Command("tesseract", "--version").CombinedOutput()
	if err != nil {
		return "not found"
	}
	lines := strings.SplitN(string(out), "\n", 2)
	return strings.TrimSpace(lines[0])
}

// DefaultTempDir returns the OS temp directory for saving OCR working files.
func DefaultTempDir() string {
	return filepath.Join(os.TempDir(), "go-GenericAgent_ocr")
}
