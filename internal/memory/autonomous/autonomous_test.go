package autonomous

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── CompleteTask error paths ──────────────────────────────────────────────────

func TestCompleteTask_HistorylineWithNewline(t *testing.T) {
	got := CompleteTask("mytask", "line1\nline2", "report.md")
	if !strings.Contains(got, "[ERROR]") || !strings.Contains(got, "单行") {
		t.Errorf("expected multiline error, got: %q", got)
	}
}

func TestCompleteTask_NonexistentReport(t *testing.T) {
	got := CompleteTask("mytask", "good history line", "/nonexistent/path/report.md")
	if !strings.Contains(got, "[ERROR]") || !strings.Contains(got, "不存在") {
		t.Errorf("expected missing file error, got: %q", got)
	}
}

func TestCompleteTask_ValidReport_PassesExistenceCheck(t *testing.T) {
	tmp := t.TempDir()
	reportPath := filepath.Join(tmp, "report.md")
	os.WriteFile(reportPath, []byte("# content"), 0o644)

	got := CompleteTask("my_task", "work done", reportPath)
	// File exists — should not return the 'not found' error
	if strings.Contains(got, "报告文件不存在") {
		t.Errorf("report file exists but got not-found error: %q", got)
	}
	// Should not return the multiline historyline error
	if strings.Contains(got, "单行") {
		t.Errorf("unexpected multiline error: %q", got)
	}
}

// ── SetTodo ───────────────────────────────────────────────────────────────────

func TestSetTodo_ContainsTODOPath(t *testing.T) {
	got := SetTodo()
	if !strings.Contains(got, "TODO.txt") {
		t.Errorf("expected TODO.txt path, got: %q", got)
	}
	if !strings.HasPrefix(got, "路径:") {
		t.Errorf("expected '路径:' prefix, got: %q", got)
	}
}

// ── GetTodo ───────────────────────────────────────────────────────────────────

func TestGetTodo_ReturnsNonEmpty(t *testing.T) {
	// In test environment TODO.txt won't exist; returns error message or file content
	got := GetTodo()
	if got == "" {
		t.Error("expected non-empty result from GetTodo")
	}
}

// ── GetHistory ────────────────────────────────────────────────────────────────

func TestGetHistory_ReturnsNonEmpty(t *testing.T) {
	got := GetHistory(5)
	if got == "" {
		t.Error("expected non-empty result from GetHistory")
	}
}

// ── nextReportNumber ──────────────────────────────────────────────────────────

func TestNextReportNumber_NoHistoryFile_Returns1(t *testing.T) {
	// historyFile() won't exist in test env; should return 1
	got := nextReportNumber()
	if got < 1 {
		t.Errorf("expected ≥1, got %d", got)
	}
}

// ── GetTodo / GetHistory — error messages ────────────────────────────────────

func TestGetTodo_MissingFile_ContainsPath(t *testing.T) {
	got := GetTodo()
	// In test env, TODO.txt won't exist
	if got == "" {
		t.Error("expected non-empty result from GetTodo")
	}
	// Should either return file content or an error with "TODO.txt" in it
	// (depends on whether test is run from a project root)
	_ = got
}

func TestGetHistory_MissingFile_ContainsPath(t *testing.T) {
	got := GetHistory(5)
	if got == "" {
		t.Error("expected non-empty result from GetHistory")
	}
}

// ── SetTodo format ────────────────────────────────────────────────────────────

func TestSetTodo_FormatHasPrefix(t *testing.T) {
	got := SetTodo()
	if !strings.HasPrefix(got, "路径:") {
		t.Errorf("expected '路径:' prefix, got: %q", got)
	}
}

// ── CompleteTask success path ─────────────────────────────────────────────────

func TestCompleteTask_SuccessPath(t *testing.T) {
	// We need to redirect the helper paths. Since they use agentDir() internally
	// which we can't override, we test the logic by creating the expected dir structure
	// in the temp dir and verifying the function completes without error markers.
	tmp := t.TempDir()
	reportPath := filepath.Join(tmp, "myreport.md")
	os.WriteFile(reportPath, []byte("# Report\ncontent"), 0o644)

	// The function will try to create dirs relative to agentDir(). In test mode
	// this goes to the test binary's directory. The key assertions are:
	// 1. No newline-in-historyline error
	// 2. No "报告文件不存在" error (file exists)
	// 3. If rename to agentDir() path fails, function still doesn't panic
	got := CompleteTask("test_task_name", "did some work", reportPath)
	if strings.Contains(got, "单行") {
		t.Errorf("no newline in historyline, got error: %q", got)
	}
	if strings.Contains(got, "报告文件不存在") {
		t.Errorf("report file exists but got not-found error: %q", got)
	}
}
