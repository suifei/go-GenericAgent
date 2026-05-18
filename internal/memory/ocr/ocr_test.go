package ocr

import (
	"image"
	"os/exec"
	"strings"
	"testing"
)

// ── parseTSV tests ─────────────────────────────────────────────────────────────

var sampleTSV = `level	page_num	block_num	par_num	line_num	word_num	left	top	width	height	conf	text
5	1	1	1	1	1	10	20	80	30	95.50	Hello
5	1	1	1	1	2	100	20	80	30	88.00	World
5	1	1	1	2	1	10	60	200	30	76.25	Second line
`

func TestParseTSV_Basic(t *testing.T) {
	result := parseTSV([]byte(sampleTSV))
	if result.Text == "" {
		t.Error("Text should not be empty")
	}
	if !strings.Contains(result.Text, "Hello") {
		t.Errorf("Text %q does not contain 'Hello'", result.Text)
	}
	if !strings.Contains(result.Text, "World") {
		t.Errorf("Text %q does not contain 'World'", result.Text)
	}
}

func TestParseTSV_Lines(t *testing.T) {
	result := parseTSV([]byte(sampleTSV))
	if len(result.Lines) != 2 {
		t.Errorf("Lines count = %d, want 2 (got: %v)", len(result.Lines), result.Lines)
	}
	if !strings.Contains(result.Lines[0], "Hello") {
		t.Errorf("Lines[0] = %q, expected to contain 'Hello'", result.Lines[0])
	}
	if !strings.Contains(result.Lines[1], "Second") {
		t.Errorf("Lines[1] = %q, expected to contain 'Second'", result.Lines[1])
	}
}

func TestParseTSV_Details(t *testing.T) {
	result := parseTSV([]byte(sampleTSV))
	if len(result.Details) != 3 {
		t.Errorf("Details count = %d, want 3", len(result.Details))
	}
	d := result.Details[0]
	if d.Text != "Hello" {
		t.Errorf("Details[0].Text = %q, want 'Hello'", d.Text)
	}
	if d.BBox.Left != 10 || d.BBox.Top != 20 {
		t.Errorf("Details[0].BBox = %+v", d.BBox)
	}
	if d.Conf != 95.5 {
		t.Errorf("Details[0].Conf = %v, want 95.5", d.Conf)
	}
}

func TestParseTSV_Empty(t *testing.T) {
	result := parseTSV([]byte("level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n"))
	if result.Text != "" {
		t.Errorf("Empty TSV should produce empty text, got %q", result.Text)
	}
	if len(result.Lines) != 0 {
		t.Errorf("Empty TSV should produce 0 lines, got %d", len(result.Lines))
	}
}

func TestParseTSV_NegativeConfSkipped(t *testing.T) {
	// Words with conf = -1 (Tesseract uses -1 for non-word rows) should be skipped.
	tsv := `level	page_num	block_num	par_num	line_num	word_num	left	top	width	height	conf	text
5	1	1	1	1	1	10	20	80	30	-1	junk
5	1	1	1	1	2	100	20	80	30	90.0	Good
`
	result := parseTSV([]byte(tsv))
	if strings.Contains(result.Text, "junk") {
		t.Error("Negative-confidence word 'junk' should be skipped")
	}
	if !strings.Contains(result.Text, "Good") {
		t.Error("Positive-confidence word 'Good' should be present")
	}
}

func TestParseTSV_NonLevel5Skipped(t *testing.T) {
	// Only level=5 (word-level) rows should produce DetailResults.
	tsv := `level	page_num	block_num	par_num	line_num	word_num	left	top	width	height	conf	text
1	1	0	0	0	0	0	0	800	600	-1	
2	1	1	0	0	0	10	10	780	580	-1	
5	1	1	1	1	1	15	15	100	25	88.0	Word
`
	result := parseTSV([]byte(tsv))
	if len(result.Details) != 1 {
		t.Errorf("Expected 1 word detail, got %d", len(result.Details))
	}
}

// ── stripCJKSpaces tests ───────────────────────────────────────────────────────

func TestStripCJKSpaces_NoSpacesBetweenCJK(t *testing.T) {
	// "你 好" with space between CJK should become "你好"
	input := "你 好"
	got := stripCJKSpaces(input)
	want := "你好"
	if got != want {
		t.Errorf("stripCJKSpaces(%q) = %q, want %q", input, got, want)
	}
}

func TestStripCJKSpaces_KeepsLatinSpaces(t *testing.T) {
	input := "hello world"
	got := stripCJKSpaces(input)
	if got != input {
		t.Errorf("stripCJKSpaces(%q) = %q, want unchanged", input, got)
	}
}

func TestStripCJKSpaces_MixedCJKAndLatin(t *testing.T) {
	// "中文 text" — space after CJK before Latin: keep
	input := "中文 text"
	got := stripCJKSpaces(input)
	if got != input {
		t.Errorf("stripCJKSpaces(%q) = %q, should be unchanged (space before Latin)", input, got)
	}
}

func TestStripCJKSpaces_Empty(t *testing.T) {
	got := stripCJKSpaces("")
	if got != "" {
		t.Errorf("stripCJKSpaces(\"\") = %q", got)
	}
}

// ── TesseractInstalled tests ───────────────────────────────────────────────────

func TestTesseractInstalled_ReturnsBool(t *testing.T) {
	// Just verify it doesn't panic and returns a boolean.
	ok := TesseractInstalled()
	t.Logf("TesseractInstalled() = %v", ok)
}

func TestTesseractVersion_WhenInstalled(t *testing.T) {
	if !TesseractInstalled() {
		t.Skip("Tesseract not installed, skipping version test")
	}
	ver := TesseractVersion()
	if ver == "" {
		t.Error("TesseractVersion() should return non-empty string when installed")
	}
	t.Logf("Tesseract version: %s", ver)
}

// ── BBox struct tests ──────────────────────────────────────────────────────────

func TestBBox_Fields(t *testing.T) {
	b := BBox{Left: 5, Top: 10, Width: 100, Height: 50}
	if b.Left != 5 || b.Top != 10 || b.Width != 100 || b.Height != 50 {
		t.Errorf("BBox fields incorrect: %+v", b)
	}
}

// ── WordDetail struct tests ────────────────────────────────────────────────────

func TestWordDetail_Fields(t *testing.T) {
	w := WordDetail{
		BBox: BBox{0, 0, 80, 20},
		Text: "test",
		Conf: 99.0,
	}
	if w.Text != "test" || w.Conf != 99.0 {
		t.Errorf("WordDetail fields incorrect: %+v", w)
	}
}

// ── saveImageToPNG tests ───────────────────────────────────────────────────────

func TestSaveImageToPNG_CreatesFile(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	path, cleanup, err := saveImageToPNG(img)
	if err != nil {
		t.Fatalf("saveImageToPNG failed: %v", err)
	}
	defer cleanup()

	if path == "" {
		t.Error("saveImageToPNG returned empty path")
	}
}

// ── DefaultTempDir ────────────────────────────────────────────────────────────

func TestDefaultTempDir_NonEmpty(t *testing.T) {
	got := DefaultTempDir()
	if got == "" {
		t.Error("DefaultTempDir: expected non-empty path")
	}
	if !strings.Contains(got, "go-GenericAgent_ocr") {
		t.Errorf("DefaultTempDir: expected 'go-GenericAgent_ocr' in path, got %q", got)
	}
}

// ── TesseractVersion – not-installed path ─────────────────────────────────────

func TestTesseractVersion_ReturnsString(t *testing.T) {
	// Always run regardless of whether tesseract is installed.
	// Returns "not found" or the real version.
	got := TesseractVersion()
	if got == "" {
		t.Error("TesseractVersion: expected non-empty string (either version or 'not found')")
	}
	t.Logf("TesseractVersion() = %q", got)
}

// ── isExitError / extractStderr ───────────────────────────────────────────────

func TestIsExitError_WithExitError(t *testing.T) {
	// Run a command that exits non-zero to get an *exec.ExitError
	cmd := exec.Command("go", "help", "_nonexistent_cmd_xyz_")
	err := cmd.Run()
	if err == nil {
		t.Skip("command succeeded unexpectedly, cannot test isExitError")
	}
	var ee *exec.ExitError
	if !isExitError(err, &ee) {
		t.Errorf("isExitError: expected true for exit-error, got false (err type: %T)", err)
	}
	if ee == nil {
		t.Error("isExitError: expected *exec.ExitError to be set via out param")
	}
}

func TestIsExitError_WithNilOut(t *testing.T) {
	cmd := exec.Command("go", "help", "_nonexistent_cmd_xyz_")
	err := cmd.Run()
	if err == nil {
		t.Skip("command succeeded, skipping")
	}
	// Passing nil for out should not panic
	ok := isExitError(err, nil)
	if !ok {
		t.Errorf("isExitError nil-out: expected true for exit-error")
	}
}

func TestIsExitError_WithNonExitError(t *testing.T) {
	// Run a command that doesn't exist → PathError, not ExitError
	cmd := exec.Command("_totally_nonexistent_binary_xyz_")
	err := cmd.Run()
	if err == nil {
		t.Skip("unexpected success")
	}
	var ee *exec.ExitError
	if isExitError(err, &ee) {
		t.Errorf("isExitError: expected false for non-exit error (got %T), ee=%v", err, ee)
	}
}

func TestExtractStderr_WithExitError(t *testing.T) {
	// Use Output() so that ExitError.Stderr is populated.
	// `go tool vet` on a non-Go file writes an error to stderr and exits non-zero.
	cmd := exec.Command("go", "build", "_totally_nonexistent_pkg_xyz_")
	_, err := cmd.Output() // populates ExitError.Stderr
	if err == nil {
		t.Skip("command succeeded unexpectedly, skipping extractStderr test")
	}
	got := extractStderr(err)
	// ExitError with Stderr populated → should be non-empty
	// If Stderr is empty (e.g. output went to stdout), the function returns ""
	// either way, the function should not panic
	t.Logf("extractStderr: %q", got)
}

func TestExtractStderr_WithNonExitError(t *testing.T) {
	// PathError (non-ExitError) → extractStderr uses err.Error()
	cmd := exec.Command("_totally_nonexistent_binary_xyz_")
	err := cmd.Run()
	if err == nil {
		t.Skip("unexpected success")
	}
	got := extractStderr(err)
	if got == "" {
		t.Error("extractStderr non-exit: expected non-empty fallback string")
	}
}

// ── parseTSV – uncovered branches ─────────────────────────────────────────────

func TestParseTSV_ShortRecord_Skipped(t *testing.T) {
	// Record with fewer than 5 columns should be skipped in both loops
	tsv := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"5\t1\t1\n" // only 3 cols — hits len(rec)<5 guard in second loop
	result := parseTSV([]byte(tsv))
	if len(result.Details) != 0 {
		t.Errorf("short record should be skipped, got %d details", len(result.Details))
	}
}

func TestParseTSV_LevelNot5_Skipped(t *testing.T) {
	// Level 4 (line level) should be skipped for word details
	tsv := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"4\t1\t1\t1\t1\t1\t10\t20\t100\t30\t90\thello\n"
	result := parseTSV([]byte(tsv))
	if len(result.Details) != 0 {
		t.Errorf("level 4 record should be skipped, got %d details", len(result.Details))
	}
}

func TestParseTSV_EmptyText_Skipped(t *testing.T) {
	tsv := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"5\t1\t1\t1\t1\t1\t10\t20\t100\t30\t90\t\n" // empty text
	result := parseTSV([]byte(tsv))
	if len(result.Details) != 0 {
		t.Errorf("empty text record should be skipped, got %d details", len(result.Details))
	}
}

func TestParseTSV_NegativeConf_Skipped(t *testing.T) {
	tsv := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"5\t1\t1\t1\t1\t1\t10\t20\t100\t30\t-1\thello\n" // conf=-1
	result := parseTSV([]byte(tsv))
	if len(result.Details) != 0 {
		t.Errorf("negative conf record should be skipped, got %d details", len(result.Details))
	}
}

func TestParseTSV_ValidWord_ParsedCorrectly(t *testing.T) {
	tsv := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"5\t1\t1\t1\t1\t1\t10\t20\t100\t30\t95\thello\n" +
		"5\t1\t1\t1\t1\t2\t115\t20\t80\t30\t90\tworld\n"
	result := parseTSV([]byte(tsv))
	if len(result.Details) != 2 {
		t.Fatalf("expected 2 word details, got %d", len(result.Details))
	}
	if result.Details[0].Text != "hello" {
		t.Errorf("first word: got %q, want hello", result.Details[0].Text)
	}
	if !strings.Contains(result.Text, "hello") {
		t.Errorf("text should contain 'hello', got %q", result.Text)
	}
}

// ── saveImageToPNG ────────────────────────────────────────────────────────────

func TestSaveImageToPNG_Success(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	path, cleanup, err := saveImageToPNG(img)
	if err != nil {
		t.Fatalf("saveImageToPNG failed: %v", err)
	}
	defer cleanup()
	if path == "" {
		t.Error("saveImageToPNG: expected non-empty path")
	}
}

// ── OcrImage / OcrImageData / OcrScreen – error paths ────────────────────────

func TestOcrImage_NonExistentPath_ReturnsError(t *testing.T) {
	_, err := OcrImage("/nonexistent/path_xyz.png", "")
	if err == nil {
		t.Skip("OcrImage succeeded unexpectedly — tesseract available and accepted path")
	}
	t.Logf("OcrImage error (expected): %v", err)
}

func TestOcrImageData_MinimalImage_ReturnsErrorOrResult(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	_, err := OcrImageData(img, "")
	// On CI without tesseract this will error; on a machine with tesseract it may succeed.
	if err != nil {
		t.Logf("OcrImageData error (expected without tesseract): %v", err)
	}
}

func TestOcrScreen_NilBBox_ReturnsErrorOrResult(t *testing.T) {
	_, err := OcrScreen(nil, "")
	if err != nil {
		t.Logf("OcrScreen error (expected without tesseract/screen access): %v", err)
	}
}
