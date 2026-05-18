package compress_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	compress "github.com/go-GenericAgent/go-GenericAgent/internal/memory/sessions"
)

// makeRawSession writes a synthetic raw-format session file and returns its path.
func makeRawSession(t *testing.T, dir string, content string) string {
	t.Helper()
	p := filepath.Join(dir, "model_responses_test.txt")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write raw session: %v", err)
	}
	return p
}

// rawSession is a synthetic raw-format session file.
// The USER and Response sections must together exceed 4500 bytes because
// compressRaw strips the ASSISTANT echo and the system prompt body — only
// Prompt-marker + USER + Response survive, and CompressSession rejects
// output < 4500 bytes.  We generate ~5 KB of "user content" inline.
var rawSession = func() string {
	userPad := strings.Repeat("This is a user message with enough content to pass the size check. ", 80)
	respPad := strings.Repeat("This is a response with enough content to pass the 4500 byte threshold check. ", 80)
	return `=== Prompt === 2026-04-03 20:13:06
You are a helpful assistant.
=== USER ===
` + userPad + `
=== ASSISTANT ===
I am a large language model. (this section will be stripped by compressRaw)
=== Response === 2026-04-03 20:13:10
` + respPad + "\n"
}()

func TestTsFmt_ValidTimestamp(t *testing.T) {
	// tsFmt is unexported; test via CompressSession output filename
	dir := t.TempDir()
	p := makeRawSession(t, dir, rawSession)
	dst, stats, err := compress.CompressSession(p, dir)
	if err != nil {
		t.Fatalf("CompressSession: %v", err)
	}
	if dst == "" {
		t.Fatal("expected non-empty dst path")
	}
	if stats == nil {
		t.Fatal("expected non-nil stats")
	}
	// Filename format: MMDD_HHMM-MMDD_HHMM.txt
	base := filepath.Base(dst)
	if !strings.HasSuffix(base, ".txt") {
		t.Errorf("expected .txt filename, got %s", base)
	}
	if !strings.Contains(base, "_") {
		t.Errorf("expected timestamp in filename, got %s", base)
	}
}

func TestCompressSession_StatsPopulated(t *testing.T) {
	dir := t.TempDir()
	p := makeRawSession(t, dir, rawSession)
	_, stats, err := compress.CompressSession(p, dir)
	if err != nil {
		t.Fatalf("CompressSession: %v", err)
	}
	if stats.Fmt == "" {
		t.Error("stats.Fmt should not be empty")
	}
	if stats.Year == "" {
		t.Error("stats.Year should not be empty")
	}
	if stats.Ratio == "" {
		t.Error("stats.Ratio should not be empty")
	}
}

func TestCompressSession_NoTimestamps_Error(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "empty.txt")
	os.WriteFile(p, []byte("no markers here"), 0o644)
	_, _, err := compress.CompressSession(p, dir)
	if err == nil {
		t.Error("expected error for file with no timestamps")
	}
}

func TestCompressSession_TooSmall_Error(t *testing.T) {
	dir := t.TempDir()
	tiny := "=== Prompt === 2026-04-03 20:13:06\nhello\n"
	p := makeRawSession(t, dir, tiny)
	_, _, err := compress.CompressSession(p, dir)
	if err == nil {
		t.Error("expected error for file too small after compression")
	}
	if err != nil && !strings.Contains(err.Error(), "small") {
		t.Errorf("expected 'small' in error, got: %v", err)
	}
}

func TestDetectFormat_Raw(t *testing.T) {
	// The raw format has plain text after Prompt marker
	// CompressSession uses detectFormat internally; test via stats.Fmt
	dir := t.TempDir()
	p := makeRawSession(t, dir, rawSession)
	_, stats, err := compress.CompressSession(p, dir)
	if err != nil {
		t.Fatalf("CompressSession: %v", err)
	}
	if stats.Fmt != "raw" {
		t.Errorf("expected fmt=raw, got %s", stats.Fmt)
	}
}

func TestExtractHistory_NoHistory_NilResult(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "nohistory.txt")
	os.WriteFile(p, []byte("no history here"), 0o644)
	hist, err := compress.ExtractHistory(p)
	if err != nil {
		t.Fatalf("ExtractHistory: %v", err)
	}
	if hist != nil {
		t.Error("expected nil history for file with no <history> blocks")
	}
}

func TestExtractHistory_WithHistory(t *testing.T) {
	dir := t.TempDir()
	content := "<history>[USER] Hello\n[Agent] Hi there</history>\n"
	p := filepath.Join(dir, "hist.txt")
	os.WriteFile(p, []byte(content), 0o644)
	hist, err := compress.ExtractHistory(p)
	if err != nil {
		t.Fatalf("ExtractHistory: %v", err)
	}
	if len(hist) != 2 {
		t.Errorf("expected 2 history lines, got %d", len(hist))
	}
}

func TestFormatHistoryBlock_Format(t *testing.T) {
	lines := []string{"[USER] hello", "[Agent] hi"}
	result := compress.FormatHistoryBlock("testsession", lines)
	if !strings.Contains(result, "SESSION: testsession") {
		t.Error("expected 'SESSION: testsession' in formatted block")
	}
	if !strings.Contains(result, "[USER] hello") {
		t.Error("expected user line in formatted block")
	}
	if !strings.Contains(result, strings.Repeat("=", 60)) {
		t.Error("expected separator in formatted block")
	}
}

func TestGlobRawFiles_FindsFiles(t *testing.T) {
	dir := t.TempDir()
	// Create matching files
	for _, name := range []string{"model_responses_1.txt", "model_responses_2.txt"} {
		os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644)
	}
	// Create non-matching file
	os.WriteFile(filepath.Join(dir, "other.txt"), []byte("x"), 0o644)

	files, err := compress.GlobRawFiles(dir)
	if err != nil {
		t.Fatalf("GlobRawFiles: %v", err)
	}
	if len(files) != 2 {
		t.Errorf("expected 2 raw files, got %d", len(files))
	}
}

func TestBatchProcess_EmptyDir_ReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	l4 := t.TempDir()
	report, err := compress.BatchProcess(dir, l4, true)
	if err != nil {
		t.Fatalf("BatchProcess: %v", err)
	}
	if report.Processed != 0 {
		t.Errorf("expected 0 processed, got %d", report.Processed)
	}
}
