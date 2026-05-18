package compress_test

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compress "github.com/go-GenericAgent/go-GenericAgent/internal/memory/sessions"
)

// ─── CompressSession — JSON format ───────────────────────────────────────────

func TestCompressSession_JSONFormat(t *testing.T) {
	// JSON format: prompt marker followed immediately by a '{' JSON object
	userPad := strings.Repeat("X", 5000)
	content := fmt.Sprintf(
		"=== Prompt === 2026-05-01 10:00:00\n{\"role\":\"user\",\"content\":%q}\n=== Response === 2026-05-01 10:00:05\n{\"role\":\"assistant\",\"content\":%q}\n",
		userPad, userPad,
	)
	dir := t.TempDir()
	p := filepath.Join(dir, "model_responses_json.txt")
	os.WriteFile(p, []byte(content), 0o644)

	_, stats, err := compress.CompressSession(p, dir)
	if err != nil {
		t.Fatalf("CompressSession (JSON): %v", err)
	}
	if stats.Fmt != "json" {
		t.Errorf("expected fmt=json, got %s", stats.Fmt)
	}
}

// ─── ExtractHistory — JSON-escaped newlines ───────────────────────────────────

func TestExtractHistory_JSONEscapedNewlines(t *testing.T) {
	// history with \n-escaped lines (JSON inline encoding)
	dir := t.TempDir()
	content := "<history>\\n[USER] question\\n[Agent] answer</history>\n"
	p := filepath.Join(dir, "escaped.txt")
	os.WriteFile(p, []byte(content), 0o644)

	hist, err := compress.ExtractHistory(p)
	if err != nil {
		t.Fatalf("ExtractHistory: %v", err)
	}
	if len(hist) < 2 {
		t.Errorf("expected ≥2 history lines from JSON-escaped block, got %d: %v", len(hist), hist)
	}
}

func TestExtractHistory_MultipleBlocks_Deduplicates(t *testing.T) {
	// Two overlapping sliding-window history blocks — should merge not duplicate
	dir := t.TempDir()
	content := strings.Join([]string{
		"=== Prompt === 2026-05-01 10:00:00",
		"<history>[USER] A\n[Agent] B\n[USER] C</history>",
		"=== Prompt === 2026-05-01 10:01:00",
		"<history>[USER] A\n[Agent] B\n[USER] C\n[Agent] D</history>",
	}, "\n")
	p := filepath.Join(dir, "multi.txt")
	os.WriteFile(p, []byte(content), 0o644)

	hist, err := compress.ExtractHistory(p)
	if err != nil {
		t.Fatalf("ExtractHistory: %v", err)
	}
	// Expect deduplicated: A, B, C, D  (not A, B, C, A, B, C, D)
	if len(hist) != 4 {
		t.Errorf("expected 4 deduped lines, got %d: %v", len(hist), hist)
	}
}

func TestExtractHistory_MissingFile(t *testing.T) {
	_, err := compress.ExtractHistory(filepath.Join(t.TempDir(), "nope.txt"))
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

// ─── FormatHistoryBlock ──────────────────────────────────────────────────────

func TestFormatHistoryBlock_EmptyLines(t *testing.T) {
	result := compress.FormatHistoryBlock("s1", nil)
	if !strings.Contains(result, "SESSION: s1") {
		t.Error("missing session name for empty lines")
	}
}

// ─── GlobRawFiles — subdirectory ─────────────────────────────────────────────

func TestGlobRawFiles_Recursive(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o755)
	os.WriteFile(filepath.Join(dir, "model_responses_a.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(sub, "model_responses_b.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(sub, "other.txt"), []byte("x"), 0o644)

	files, err := compress.GlobRawFiles(dir)
	if err != nil {
		t.Fatalf("GlobRawFiles: %v", err)
	}
	if len(files) != 2 {
		t.Errorf("expected 2 files (root+sub), got %d: %v", len(files), files)
	}
}

// ─── BatchProcess ────────────────────────────────────────────────────────────

// makeOldRawFile writes a valid (>4500B compressed) raw session file and
// sets its mtime to 3 hours ago so BatchProcess won't skip it as "recent".
func makeOldRawFile(t *testing.T, dir, name string) string {
	t.Helper()
	pad := strings.Repeat("user message padding to exceed the 4500 byte minimum threshold. ", 80)
	resp := strings.Repeat("model response padding to exceed the 4500 byte minimum threshold well. ", 80)
	content := "=== Prompt === 2026-05-01 09:00:00\nSystem prompt here.\n" +
		"=== USER ===\n" + pad + "\n" +
		"=== ASSISTANT ===\nEcho (stripped)\n" +
		"=== Response === 2026-05-01 09:01:00\n" + resp + "\n"
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	old := time.Now().Add(-3 * time.Hour)
	os.Chtimes(p, old, old)
	return p
}

func TestBatchProcess_DryRun_CountsCorrectly(t *testing.T) {
	srcDir := t.TempDir()
	l4Dir := t.TempDir()
	makeOldRawFile(t, srcDir, "model_responses_001.txt")
	makeOldRawFile(t, srcDir, "model_responses_002.txt")

	report, err := compress.BatchProcess(srcDir, l4Dir, true)
	if err != nil {
		t.Fatalf("BatchProcess: %v", err)
	}
	if report.Processed < 1 {
		t.Errorf("expected ≥1 processed, got %d (skipped=%d)", report.Processed, report.Skipped)
	}
	if report.DeletedRaw != 0 {
		t.Errorf("dry-run should not delete files, got %d deleted", report.DeletedRaw)
	}
}

func TestBatchProcess_DryRun_NoFilesWritten(t *testing.T) {
	srcDir := t.TempDir()
	l4Dir := t.TempDir()
	makeOldRawFile(t, srcDir, "model_responses_x.txt")

	_, err := compress.BatchProcess(srcDir, l4Dir, true)
	if err != nil {
		t.Fatalf("BatchProcess: %v", err)
	}
	// Dry run — no zip or all_histories.txt should be written in l4Dir
	entries, _ := os.ReadDir(l4Dir)
	if len(entries) != 0 {
		t.Errorf("dry-run should write no files to l4Dir, found: %v", entries)
	}
}

func TestBatchProcess_NotDryRun_WritesHistories(t *testing.T) {
	srcDir := t.TempDir()
	l4Dir := t.TempDir()
	// Create a session that includes a history block so all_histories.txt gets content
	pad := strings.Repeat("content to pad the session above the 4500 byte minimum threshold okay. ", 80)
	resp := strings.Repeat("response padding content for this test session file to exceed threshold x. ", 80)
	content := "=== Prompt === 2026-05-01 08:00:00\nSys.\n" +
		"=== USER ===\n" + pad + "\n" +
		"<history>[USER] What?\n[Agent] This.</history>\n" +
		"=== ASSISTANT ===\nEcho\n" +
		"=== Response === 2026-05-01 08:01:00\n" + resp + "\n"
	p := filepath.Join(srcDir, "model_responses_hist.txt")
	os.WriteFile(p, []byte(content), 0o644)
	old := time.Now().Add(-3 * time.Hour)
	os.Chtimes(p, old, old)

	report, err := compress.BatchProcess(srcDir, l4Dir, false)
	if err != nil {
		t.Fatalf("BatchProcess: %v", err)
	}
	if report.Processed < 1 {
		t.Errorf("expected ≥1 processed, got %d", report.Processed)
	}
	// all_histories.txt should exist
	histPath := filepath.Join(l4Dir, "all_histories.txt")
	if _, err := os.Stat(histPath); err != nil {
		t.Errorf("expected all_histories.txt to be created: %v", err)
	}
}

// ─── CompressSession — append-to-existing-zip path ───────────────────────────

func TestBatchProcess_NotDryRun_AppendToExistingZip(t *testing.T) {
	srcDir := t.TempDir()
	l4Dir := t.TempDir()

	// Pre-create a zip with a dummy entry in the expected month key
	monthKey := "2026-05"
	zpath := filepath.Join(l4Dir, monthKey+".zip")
	{
		f, _ := os.Create(zpath)
		zw := zip.NewWriter(f)
		w, _ := zw.Create("old-entry.txt")
		w.Write([]byte("existing"))
		zw.Close()
		f.Close()
	}

	makeOldRawFile(t, srcDir, "model_responses_newentry.txt")

	report, err := compress.BatchProcess(srcDir, l4Dir, false)
	if err != nil {
		t.Fatalf("BatchProcess: %v", err)
	}
	if report.Processed < 1 {
		t.Errorf("expected ≥1 processed, got %d", report.Processed)
	}
	// The zip should still exist and contain the old entry
	zr, err := zip.OpenReader(zpath)
	if err != nil {
		t.Fatalf("expected zip to remain valid: %v", err)
	}
	defer zr.Close()
	names := make([]string, len(zr.File))
	for i, f := range zr.File {
		names[i] = f.Name
	}
	foundOld := false
	for _, n := range names {
		if n == "old-entry.txt" {
			foundOld = true
		}
	}
	if !foundOld {
		t.Errorf("expected 'old-entry.txt' preserved in zip, got: %v", names)
	}
}
