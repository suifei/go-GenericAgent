// White-box tests for unexported functions in chatcommon.
// Uses package chatcommon (not chatcommon_test) to access unexported symbols.
package chatcommon

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── parsePairs ────────────────────────────────────────────────────────────────

const sampleLog = `=== Prompt ===
[{"role":"user","content":[{"type":"text","text":"What is 1+1?"}]}]
=== Response ===
The answer is 2.
=== Prompt ===
[{"role":"user","content":[{"type":"text","text":"And 2+2?"}]}]
=== Response ===
That is 4.
`

func TestParsePairs_BasicRound(t *testing.T) {
	pairs := parsePairs(sampleLog)
	if len(pairs) != 2 {
		t.Fatalf("parsePairs: got %d pairs, want 2", len(pairs))
	}
}

func TestParsePairs_PromptContent(t *testing.T) {
	pairs := parsePairs(sampleLog)
	if len(pairs) < 1 {
		t.Fatal("parsePairs: no pairs")
	}
	if pairs[0].prompt == "" {
		t.Error("parsePairs: first prompt is empty")
	}
	if pairs[0].response != "The answer is 2." {
		t.Errorf("parsePairs: first response: got %q", pairs[0].response)
	}
}

func TestParsePairs_SecondRound(t *testing.T) {
	pairs := parsePairs(sampleLog)
	if len(pairs) < 2 {
		t.Fatal("parsePairs: need 2 pairs")
	}
	if pairs[1].response != "That is 4." {
		t.Errorf("parsePairs second response: got %q", pairs[1].response)
	}
}

func TestParsePairs_EmptyContent(t *testing.T) {
	pairs := parsePairs("")
	if len(pairs) != 0 {
		t.Errorf("parsePairs empty: got %d pairs", len(pairs))
	}
}

func TestParsePairs_IncompletePromptIgnored(t *testing.T) {
	// Prompt without a following Response should produce no pair
	log := `=== Prompt ===
hello
`
	pairs := parsePairs(log)
	if len(pairs) != 0 {
		t.Errorf("parsePairs incomplete prompt: got %d pairs, want 0", len(pairs))
	}
}

func TestParsePairs_UnknownLabelIgnored(t *testing.T) {
	// Labels other than "Prompt" and "Response" are ignored
	log := `=== Garbage ===
should be ignored
=== Prompt ===
[{"role":"user","content":[{"type":"text","text":"hi"}]}]
=== Response ===
reply
`
	pairs := parsePairs(log)
	if len(pairs) != 1 {
		t.Errorf("parsePairs unknown label: got %d pairs, want 1", len(pairs))
	}
}

func TestParsePairs_MultilineResponse(t *testing.T) {
	log := `=== Prompt ===
prompt text
=== Response ===
line one
line two
line three
`
	pairs := parsePairs(log)
	if len(pairs) != 1 {
		t.Fatalf("parsePairs multiline: got %d pairs", len(pairs))
	}
	for _, want := range []string{"line one", "line two", "line three"} {
		found := false
		for _, l := range []string{pairs[0].response} {
			if l == want || containsStr(l, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("parsePairs multiline: %q not in response %q", want, pairs[0].response)
		}
	}
}

// ── previewText / lastSummary ─────────────────────────────────────────────────

func TestPreviewText_UsesSummaryIfPresent(t *testing.T) {
	pairs := []msgPair{
		{prompt: "p1", response: "response with <summary>the summary</summary> done"},
	}
	got := previewText(pairs)
	if got != "the summary" {
		t.Errorf("previewText summary: got %q, want %q", got, "the summary")
	}
}

func TestPreviewText_FallsBackToFirstUser(t *testing.T) {
	// No summary → extract first user text from prompt JSON (single message object)
	prompt := `{"role":"user","content":[{"type":"text","text":"What time is it?"}]}`
	pairs := []msgPair{{prompt: prompt, response: "no summary here"}}
	got := previewText(pairs)
	if got != "What time is it?" {
		t.Errorf("previewText fallback: got %q", got)
	}
}

func TestLastSummary_LastWins(t *testing.T) {
	pairs := []msgPair{
		{response: "<summary>first summary</summary>"},
		{response: "<summary>second summary</summary>"},
	}
	got := lastSummary(pairs)
	if got != "second summary" {
		t.Errorf("lastSummary last: got %q, want %q", got, "second summary")
	}
}

func TestLastSummary_NonePresent(t *testing.T) {
	pairs := []msgPair{{response: "no summary"}}
	got := lastSummary(pairs)
	if got != "" {
		t.Errorf("lastSummary none: got %q, want empty", got)
	}
}

// ── helper ────────────────────────────────────────────────────────────────────

func TestFirstUserText_InvalidJSONPrompt_Skipped(t *testing.T) {
	// Pairs with bad JSON prompt are skipped; only valid one is returned
	pairs := []msgPair{
		{prompt: "not-json-at-all", response: "r1"},
		{prompt: `{"role":"user","content":[{"type":"text","text":"real question"}]}`, response: "r2"},
	}
	got := firstUserText(pairs)
	if got != "real question" {
		t.Errorf("firstUserText bad json: got %q, want %q", got, "real question")
	}
}

func TestFirstUserText_ContentNotArray_Skipped(t *testing.T) {
	// content is a string, not []any → skip to next
	pairs := []msgPair{
		{prompt: `{"role":"user","content":"plain string"}`, response: "r1"},
		{prompt: `{"role":"user","content":[{"type":"text","text":"answer"}]}`, response: "r2"},
	}
	got := firstUserText(pairs)
	if got != "answer" {
		t.Errorf("firstUserText non-array content: got %q", got)
	}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub ||
		func() bool {
			for i := 0; i <= len(s)-len(sub); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}

// ── firstUserText: filtered text blocks ──────────────────────────────────────

func TestFirstUserText_SkipsWorkingMemoryPrefix(t *testing.T) {
	// Text starting with "### [WORKING MEMORY]" must be skipped; second pair is returned.
	pairs := []msgPair{
		{prompt: `{"role":"user","content":[{"type":"text","text":"### [WORKING MEMORY] notes here"}]}`, response: "r1"},
		{prompt: `{"role":"user","content":[{"type":"text","text":"real task question"}]}`, response: "r2"},
	}
	got := firstUserText(pairs)
	if got != "real task question" {
		t.Errorf("skip working memory: got %q, want %q", got, "real task question")
	}
}

func TestFirstUserText_SkipsHistoryContent(t *testing.T) {
	// Text containing "<history>" must be skipped.
	pairs := []msgPair{
		{prompt: `{"role":"user","content":[{"type":"text","text":"<history>old context</history>"}]}`, response: "r1"},
		{prompt: `{"role":"user","content":[{"type":"text","text":"actual user question"}]}`, response: "r2"},
	}
	got := firstUserText(pairs)
	if got != "actual user question" {
		t.Errorf("skip history block: got %q, want %q", got, "actual user question")
	}
}

// ── ListContinueSessions ──────────────────────────────────────────────────────

func TestListContinueSessions_NoDirReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	got := ListContinueSessions(dir, "")
	if len(got) != 0 {
		t.Errorf("expected empty when no dir, got %v", got)
	}
}

func TestListContinueSessions_WithSession(t *testing.T) {
	dir := t.TempDir()
	mrDir := filepath.Join(dir, "temp", "model_responses")
	_ = os.MkdirAll(mrDir, 0o755)

	logContent := "=== Prompt ===\n" +
		`{"role":"user","content":[{"type":"text","text":"What is 1+1?"}]}` + "\n" +
		"=== Response ===\n2\n"
	_ = os.WriteFile(filepath.Join(mrDir, "model_responses_20240101.txt"), []byte(logContent), 0o644)

	got := ListContinueSessions(dir, "")
	if len(got) != 1 {
		t.Fatalf("expected 1 session, got %d", len(got))
	}
	if got[0].Rounds != 1 {
		t.Errorf("expected 1 round, got %d", got[0].Rounds)
	}
}

func TestListContinueSessions_ExcludeSuffix(t *testing.T) {
	dir := t.TempDir()
	mrDir := filepath.Join(dir, "temp", "model_responses")
	_ = os.MkdirAll(mrDir, 0o755)

	logContent := "=== Prompt ===\nhello\n=== Response ===\nworld\n"
	_ = os.WriteFile(filepath.Join(mrDir, "model_responses_current.txt"), []byte(logContent), 0o644)
	_ = os.WriteFile(filepath.Join(mrDir, "model_responses_old.txt"), []byte(logContent), 0o644)

	got := ListContinueSessions(dir, "_current.txt")
	if len(got) != 1 {
		t.Errorf("exclude suffix: expected 1 session, got %d", len(got))
	}
}

func TestListContinueSessions_SkipsFilesWithNoPairs(t *testing.T) {
	dir := t.TempDir()
	mrDir := filepath.Join(dir, "temp", "model_responses")
	_ = os.MkdirAll(mrDir, 0o755)

	// File that matches name pattern but has no Prompt/Response pairs
	_ = os.WriteFile(filepath.Join(mrDir, "model_responses_nopairs.txt"), []byte("no pairs here"), 0o644)

	got := ListContinueSessions(dir, "")
	if len(got) != 0 {
		t.Errorf("file with no pairs should be skipped, got %v", got)
	}
}

func TestListContinueSessions_SkipsSubdirectories(t *testing.T) {
	dir := t.TempDir()
	mrDir := filepath.Join(dir, "temp", "model_responses")
	_ = os.MkdirAll(mrDir, 0o755)
	// Create a subdirectory that matches the name pattern prefix check
	_ = os.MkdirAll(filepath.Join(mrDir, "model_responses_subdir"), 0o755)

	got := ListContinueSessions(dir, "")
	if len(got) != 0 {
		t.Errorf("subdirectories should be skipped, got %v", got)
	}
}

func TestListContinueSessions_SkipsNonMatchingFiles(t *testing.T) {
	dir := t.TempDir()
	mrDir := filepath.Join(dir, "temp", "model_responses")
	_ = os.MkdirAll(mrDir, 0o755)
	// File that doesn't match "model_responses_*.txt" naming pattern
	_ = os.WriteFile(filepath.Join(mrDir, "other_file.json"), []byte("{}"), 0o644)

	got := ListContinueSessions(dir, "")
	if len(got) != 0 {
		t.Errorf("non-matching file should be skipped, got %v", got)
	}
}

// ── ContinueListText ──────────────────────────────────────────────────────────

func TestContinueListText_NoSessions(t *testing.T) {
	dir := t.TempDir()
	got := ContinueListText(dir)
	if !strings.Contains(got, "没有找到") {
		t.Errorf("expected '没有找到' message, got %q", got)
	}
}

func TestContinueListText_WithSessions(t *testing.T) {
	dir := t.TempDir()
	mrDir := filepath.Join(dir, "temp", "model_responses")
	_ = os.MkdirAll(mrDir, 0o755)

	for i := 0; i < 3; i++ {
		logContent := fmt.Sprintf(
			"=== Prompt ===\n{\"role\":\"user\",\"content\":[{\"type\":\"text\",\"text\":\"task %d\"}]}\n=== Response ===\ndone %d\n",
			i, i)
		_ = os.WriteFile(
			filepath.Join(mrDir, fmt.Sprintf("model_responses_%04d.txt", i)),
			[]byte(logContent), 0o644)
	}

	got := ContinueListText(dir)
	if !strings.Contains(got, "历史会话列表") {
		t.Errorf("expected list heading, got %q", got)
	}
	if !strings.Contains(got, "1.") {
		t.Errorf("expected numbered list, got %q", got)
	}
}

func TestContinueListText_LongPreviewTruncated(t *testing.T) {
	dir := t.TempDir()
	mrDir := filepath.Join(dir, "temp", "model_responses")
	_ = os.MkdirAll(mrDir, 0o755)

	// Build a prompt with a very long summary (> 80 chars) so preview is truncated.
	longSummary := strings.Repeat("abcdefgh", 15) // 120 chars > 80
	logContent := fmt.Sprintf(
		"=== Prompt ===\nhello\n=== Response ===\n<summary>%s</summary>\n", longSummary)
	_ = os.WriteFile(filepath.Join(mrDir, "model_responses_long.txt"), []byte(logContent), 0o644)

	got := ContinueListText(dir)
	// Should contain the ellipsis from truncation
	if !strings.Contains(got, "…") {
		t.Errorf("expected truncation ellipsis in listing, got %q", got)
	}
}

func TestContinueListText_MoreThan10Sessions_Truncates(t *testing.T) {
	dir := t.TempDir()
	mrDir := filepath.Join(dir, "temp", "model_responses")
	_ = os.MkdirAll(mrDir, 0o755)

	// Create 12 sessions — only first 10 should appear in the output.
	for i := 0; i < 12; i++ {
		logContent := fmt.Sprintf(
			"=== Prompt ===\n{\"role\":\"user\",\"content\":[{\"type\":\"text\",\"text\":\"item %02d\"}]}\n=== Response ===\ndone\n",
			i)
		_ = os.WriteFile(
			filepath.Join(mrDir, fmt.Sprintf("model_responses_%04d.txt", i)),
			[]byte(logContent), 0o644)
	}

	got := ContinueListText(dir)
	// Output should have list item "10." but NOT list item "11."
	// List items are formatted as "\n<N>." at the start of a new numbered line.
	if !strings.Contains(got, "\n10.") {
		t.Errorf("expected list item 10 in output, got %q", got)
	}
	if strings.Contains(got, "\n11.") {
		t.Errorf("should not have list item 11, got %q", got)
	}
}

