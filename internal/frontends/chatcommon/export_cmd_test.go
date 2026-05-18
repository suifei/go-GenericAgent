package chatcommon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── assistantText ─────────────────────────────────────────────────────────────

func TestAssistantText_PlainText(t *testing.T) {
	got := assistantText("Hello, this is a plain response.")
	if got != "Hello, this is a plain response." {
		t.Errorf("got %q", got)
	}
}

func TestAssistantText_TrimsWhitespace(t *testing.T) {
	got := assistantText("  trimmed  \n")
	if got != "trimmed" {
		t.Errorf("got %q, want %q", got, "trimmed")
	}
}

func TestAssistantText_JSONBlockArray_ExtractsText(t *testing.T) {
	// JSON content-block array as serialized by the agent
	body := `[{"type":"text","text":"First part"},{"type":"text","text":"Second part"}]`
	got := assistantText(body)
	if !strings.Contains(got, "First part") {
		t.Errorf("expected 'First part' in %q", got)
	}
	if !strings.Contains(got, "Second part") {
		t.Errorf("expected 'Second part' in %q", got)
	}
}

func TestAssistantText_JSONBlockArray_SkipsEmptyText(t *testing.T) {
	body := `[{"type":"text","text":""},{"type":"text","text":"Real content"}]`
	got := assistantText(body)
	if got != "Real content" {
		t.Errorf("got %q, want %q", got, "Real content")
	}
}

func TestAssistantText_JSONBlockArray_UnescapesNewlines(t *testing.T) {
	body := `[{"type":"text","text":"line1\nline2"}]`
	got := assistantText(body)
	if !strings.Contains(got, "\n") {
		t.Errorf("expected unescaped newline in %q", got)
	}
}

func TestAssistantText_JSONBlockArray_UnescapesQuotes(t *testing.T) {
	body := `[{"type":"text","text":"he said \"hi\""}]`
	got := assistantText(body)
	if !strings.Contains(got, `"hi"`) {
		t.Errorf("expected unescaped quote in %q", got)
	}
}

func TestAssistantText_JSONBlockArray_SkipsToolUseBlocks(t *testing.T) {
	// A tool_use block has no "text" field — should produce no output
	body := `[{"type":"tool_use","id":"t1","name":"bash","input":{}}]`
	got := assistantText(body)
	if strings.Contains(got, "tool_use") || strings.Contains(got, "bash") {
		t.Errorf("tool_use block should not appear in text: %q", got)
	}
}

// ── ExportToTemp ──────────────────────────────────────────────────────────────

func TestExportToTemp_CreatesFile(t *testing.T) {
	dir := t.TempDir()
	path, err := ExportToTemp(dir, "hello world", "notes.md")
	if err != nil {
		t.Fatalf("ExportToTemp: %v", err)
	}
	if !strings.HasSuffix(path, "notes.md") {
		t.Errorf("unexpected path: %q", path)
	}
	// File should be under scriptDir/temp/
	wantDir := filepath.Join(dir, "temp")
	if !strings.HasPrefix(path, wantDir) {
		t.Errorf("path %q not under %q", path, wantDir)
	}
}

func TestExportToTemp_AddsExtension(t *testing.T) {
	dir := t.TempDir()
	path, err := ExportToTemp(dir, "content", "report")
	if err != nil {
		t.Fatalf("ExportToTemp: %v", err)
	}
	if filepath.Ext(path) != ".md" {
		t.Errorf("expected .md extension, got %q", filepath.Ext(path))
	}
}

func TestExportToTemp_EmptyNameUsesTimestamp(t *testing.T) {
	dir := t.TempDir()
	path, err := ExportToTemp(dir, "content", "")
	if err != nil {
		t.Fatalf("ExportToTemp: %v", err)
	}
	base := filepath.Base(path)
	if !strings.HasPrefix(base, "export_") {
		t.Errorf("expected export_ prefix for empty name, got %q", base)
	}
}

func TestExportToTemp_PreservesExistingExtension(t *testing.T) {
	dir := t.TempDir()
	path, err := ExportToTemp(dir, "content", "data.txt")
	if err != nil {
		t.Fatalf("ExportToTemp: %v", err)
	}
	if filepath.Ext(path) != ".txt" {
		t.Errorf("expected .txt extension, got %q", filepath.Ext(path))
	}
}

// ── LastAssistantText ─────────────────────────────────────────────────────────

func TestLastAssistantText_NoHistory_ReturnsEmpty(t *testing.T) {
	got := LastAssistantText("/nonexistent/path.log", false)
	if got != "" {
		t.Errorf("hasHistory=false should return empty, got %q", got)
	}
}

func TestLastAssistantText_MissingFile_ReturnsEmpty(t *testing.T) {
	got := LastAssistantText("/nonexistent/path.log", true)
	if got != "" {
		t.Errorf("missing file should return empty, got %q", got)
	}
}

func TestLastAssistantText_ValidLog_ReturnsLastResponse(t *testing.T) {
	logContent := "=== Prompt ===\nhello\n=== Response ===\nThis is the assistant reply.\n"
	dir := t.TempDir()
	logPath := filepath.Join(dir, "model_responses.log")
	if err := os.WriteFile(logPath, []byte(logContent), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	got := LastAssistantText(logPath, true)
	if !strings.Contains(got, "assistant reply") {
		t.Errorf("expected 'assistant reply' in result, got %q", got)
	}
}

func TestLastAssistantText_NoPairsInLog_ReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "nopairs.log")
	// File exists but has no valid Prompt/Response pairs
	if err := os.WriteFile(logPath, []byte("=== SomeOtherSection ===\ncontent here\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	got := LastAssistantText(logPath, true)
	if got != "" {
		t.Errorf("no pairs: expected empty string, got %q", got)
	}
}
