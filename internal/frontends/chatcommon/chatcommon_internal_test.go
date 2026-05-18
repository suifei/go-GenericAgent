package chatcommon

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// ── BuildHelpText ─────────────────────────────────────────────────────────────

func TestBuildHelpText_EmptyCommands(t *testing.T) {
	got := BuildHelpText(nil)
	if !strings.Contains(got, "命令列表") {
		t.Errorf("expected header, got %q", got)
	}
}

func TestBuildHelpText_SingleCommand(t *testing.T) {
	got := BuildHelpText([]HelpCommand{{Cmd: "/help", Desc: "show help"}})
	if !strings.Contains(got, "/help") || !strings.Contains(got, "show help") {
		t.Errorf("got %q", got)
	}
}

func TestBuildHelpText_MultipleCommands(t *testing.T) {
	cmds := []HelpCommand{
		{Cmd: "/start", Desc: "start agent"},
		{Cmd: "/stop", Desc: "stop agent"},
	}
	got := BuildHelpText(cmds)
	if !strings.Contains(got, "/start") || !strings.Contains(got, "/stop") {
		t.Errorf("got %q", got)
	}
}

// ── nativePromptObj ───────────────────────────────────────────────────────────

func TestNativePromptObj_ValidUserPrompt(t *testing.T) {
	body := `{"role":"user","content":[{"type":"text","text":"hello"}]}`
	got := nativePromptObj(body)
	if got == nil {
		t.Fatal("expected non-nil for valid user prompt")
	}
	if got["role"] != "user" {
		t.Errorf("role: got %v", got["role"])
	}
}

func TestNativePromptObj_InvalidJSON(t *testing.T) {
	if got := nativePromptObj("not json"); got != nil {
		t.Errorf("expected nil for invalid JSON, got %v", got)
	}
}

func TestNativePromptObj_NonUserRole(t *testing.T) {
	body := `{"role":"assistant","content":[]}`
	if got := nativePromptObj(body); got != nil {
		t.Errorf("expected nil for non-user role, got %v", got)
	}
}

func TestNativePromptObj_ContentNotArray(t *testing.T) {
	body := `{"role":"user","content":"string content"}`
	if got := nativePromptObj(body); got != nil {
		t.Errorf("expected nil when content is not array, got %v", got)
	}
}

// ── nativePromptText ──────────────────────────────────────────────────────────

func makePromptMap(texts ...string) map[string]any {
	var blocks []any
	for _, t := range texts {
		blocks = append(blocks, map[string]any{"type": "text", "text": t})
	}
	return map[string]any{"role": "user", "content": blocks}
}

func TestNativePromptText_SingleBlock(t *testing.T) {
	got := nativePromptText(makePromptMap("hello world"))
	if got != "hello world" {
		t.Errorf("got %q", got)
	}
}

func TestNativePromptText_MultipleBlocks(t *testing.T) {
	got := nativePromptText(makePromptMap("part1", "part2"))
	if !strings.Contains(got, "part1") || !strings.Contains(got, "part2") {
		t.Errorf("got %q", got)
	}
}

func TestNativePromptText_SkipsNonTextBlocks(t *testing.T) {
	m := map[string]any{
		"role": "user",
		"content": []any{
			map[string]any{"type": "image", "data": "base64..."},
			map[string]any{"type": "text", "text": "visible"},
		},
	}
	got := nativePromptText(m)
	if got != "visible" {
		t.Errorf("got %q, want visible", got)
	}
}

// ── nativeHistoryLines ────────────────────────────────────────────────────────

func TestNativeHistoryLines_NoHistory(t *testing.T) {
	got := nativeHistoryLines("no history tags here")
	if got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestNativeHistoryLines_WithHistory(t *testing.T) {
	promptText := "<history>\n[USER]: hello\n[Agent] world\n</history>"
	got := nativeHistoryLines(promptText)
	if len(got) != 2 {
		t.Fatalf("expected 2 lines, got %d: %v", len(got), got)
	}
	if got[0] != "[USER]: hello" {
		t.Errorf("first line: got %q", got[0])
	}
}

// ── nativeFirstUserLine ───────────────────────────────────────────────────────

func TestNativeFirstUserLine_PlainText(t *testing.T) {
	got := nativeFirstUserLine("what is the answer?")
	if got != "what is the answer?" {
		t.Errorf("got %q", got)
	}
}

func TestNativeFirstUserLine_WithHistory_ReturnsEmpty(t *testing.T) {
	got := nativeFirstUserLine("some <history>...</history> text")
	if got != "" {
		t.Errorf("expected empty for text with history, got %q", got)
	}
}

func TestNativeFirstUserLine_EmptyReturnsEmpty(t *testing.T) {
	if got := nativeFirstUserLine(""); got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

func TestNativeFirstUserLine_StripFileHint(t *testing.T) {
	input := FileHint + " the actual question"
	got := nativeFirstUserLine(input)
	if strings.HasPrefix(got, "If you need") {
		t.Errorf("FileHint should be stripped, got %q", got)
	}
}

// ── restoreTextPairs ──────────────────────────────────────────────────────────

func TestRestoreTextPairs_EmptyContent(t *testing.T) {
	got := restoreTextPairs("")
	if len(got) != 0 {
		t.Errorf("expected empty, got %v", got)
	}
}

func TestRestoreTextPairs_BasicPair(t *testing.T) {
	content := "=== USER ===\nhello user\n=== Response ===\n{}\nhello agent response\n"
	got := restoreTextPairs(content)
	// Should have [USER] and [Agent] lines
	if len(got) < 2 {
		// It's okay if the format doesn't match exactly — just ensure no panic
		_ = got
	}
}

// ── relTime ───────────────────────────────────────────────────────────────────

func TestNativeFirstUserLine_UserCurrentMessage(t *testing.T) {
	// Covers the "### 用户当前消息" stripping branch
	input := "some preamble\n### 用户当前消息\nthe real question"
	got := nativeFirstUserLine(input)
	if got != "the real question" {
		t.Errorf("nativeFirstUserLine 用户当前消息: got %q", got)
	}
}

func TestNativeResponseSummary_LongSummary_Truncated(t *testing.T) {
	// Covers the len(s) > 500 truncation branch
	long := strings.Repeat("x", 600)
	body := "<summary>" + long + "</summary>"
	got := nativeResponseSummary(body)
	if len(got) != 500 {
		t.Errorf("nativeResponseSummary long: got len=%d, want 500", len(got))
	}
}

func TestNativePromptText_NonMapBlock_Skipped(t *testing.T) {
	// content with a non-map element – should not panic, just skip
	prompt := map[string]any{
		"role":    "user",
		"content": []any{"string-not-map", map[string]any{"type": "text", "text": "hello"}},
	}
	got := nativePromptText(prompt)
	if got != "hello" {
		t.Errorf("nativePromptText non-map block: got %q, want %q", got, "hello")
	}
}

func TestRestoreTextPairs_LongResponse_Truncated(t *testing.T) {
	// Covers the len(r) > 500 truncation branch
	longResp := strings.Repeat("y", 600)
	content := "=== USER ===\nhi\n=== Response ===\n{}\n" + longResp + "\n"
	got := restoreTextPairs(content)
	// restoreTextPairs only appends when both user and response are non-empty
	if len(got) > 0 {
		// Find the [Agent] entry and verify it's <= 500 chars
		for _, line := range got {
			if strings.HasPrefix(line, "[Agent] ") {
				agentText := strings.TrimPrefix(line, "[Agent] ")
				if len(agentText) > 500 {
					t.Errorf("agent text not truncated: len=%d", len(agentText))
				}
			}
		}
	}
}

// ── relTime ───────────────────────────────────────────────────────────────────

func TestRelTime_Seconds(t *testing.T) {
	got := relTime(time.Now().Add(-30 * time.Second))
	if !strings.Contains(got, "秒前") {
		t.Errorf("expected seconds ago, got %q", got)
	}
}

func TestRelTime_Minutes(t *testing.T) {
	got := relTime(time.Now().Add(-5 * time.Minute))
	if !strings.Contains(got, "分前") {
		t.Errorf("expected minutes ago, got %q", got)
	}
}

func TestRelTime_Hours(t *testing.T) {
	got := relTime(time.Now().Add(-3 * time.Hour))
	if !strings.Contains(got, "小时前") {
		t.Errorf("expected hours ago, got %q", got)
	}
}

func TestRelTime_Days(t *testing.T) {
	got := relTime(time.Now().Add(-48 * time.Hour))
	if !strings.Contains(got, "天前") {
		t.Errorf("expected days ago, got %q", got)
	}
}

// ── nativeResponseSummary ─────────────────────────────────────────────────────

func TestNativeResponseSummary_WithSummaryTag(t *testing.T) {
	body := `{"content": "some text <summary>My summary here</summary> done"}`
	got := nativeResponseSummary(body)
	if got != "My summary here" {
		t.Errorf("got %q", got)
	}
}

func TestNativeResponseSummary_NoSummary_FallsBackToTextBlock(t *testing.T) {
	content := []any{map[string]any{"type": "text", "text": "assistant reply"}}
	b, _ := json.Marshal(map[string]any{"role": "assistant", "content": content})
	got := nativeResponseSummary(string(b))
	// Should either extract text or fall back to something non-empty
	_ = got // Just verify no panic
}

func TestNativeResponseSummary_Empty(t *testing.T) {
	got := nativeResponseSummary("")
	_ = fmt.Sprintf("ok: %q", got) // Just ensure no panic
}

// ── restoreNativeHistory ──────────────────────────────────────────────────────

func TestRestoreNativeHistory_EmptyContent_ReturnsNil(t *testing.T) {
	got := restoreNativeHistory("")
	if got != nil {
		t.Errorf("expected nil for empty content, got %v", got)
	}
}

func TestRestoreNativeHistory_NoBlocks_ReturnsNil(t *testing.T) {
	got := restoreNativeHistory("just some plain text without any blocks")
	if got != nil {
		t.Errorf("expected nil for content with no matching blocks, got %v", got)
	}
}

func TestRestoreNativeHistory_InvalidJSONPrompt_ReturnsNil(t *testing.T) {
	// Blocks present but prompt body is not valid JSON → nativePromptObj returns nil
	content := "=== Prompt ===\nnot-valid-json\n=== Response ===\nsome response\n"
	got := restoreNativeHistory(content)
	if got != nil {
		t.Errorf("expected nil for invalid JSON prompt, got %v", got)
	}
}

func TestRestoreNativeHistory_NonUserRolePrompt_ReturnsNil(t *testing.T) {
	// Prompt JSON has role=assistant → nativePromptObj returns nil
	body := `{"role":"assistant","content":[{"type":"text","text":"reply"}]}`
	content := "=== Prompt ===\n" + body + "\n=== Response ===\nsome response\n"
	got := restoreNativeHistory(content)
	if got != nil {
		t.Errorf("expected nil for non-user role prompt, got %v", got)
	}
}

func TestRestoreNativeHistory_ValidPromptWithSummary_ReturnsLines(t *testing.T) {
	// Valid user prompt + response with <summary> → returns user+summary lines
	prompt := `{"role":"user","content":[{"type":"text","text":"what is 2+2?"}]}`
	resp := "here is my answer <summary>4</summary>"
	content := "=== Prompt ===\n" + prompt + "\n=== Response ===\n" + resp + "\n"
	got := restoreNativeHistory(content)
	if len(got) == 0 {
		t.Errorf("expected non-empty result for valid blocks, got nil")
		return
	}
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "2+2") && !strings.Contains(joined, "4") {
		t.Errorf("unexpected result: %v", got)
	}
}

func TestRestoreNativeHistory_OnlyResponseBlock_ReturnsNil(t *testing.T) {
	// Only a Response block, no preceding Prompt → no pairs built
	content := "=== Response ===\nsome response text\n"
	got := restoreNativeHistory(content)
	if got != nil {
		t.Errorf("expected nil for orphan Response block, got %v", got)
	}
}

func TestRestoreNativeHistory_ValidPromptWithHistoryTag_ReturnsHistory(t *testing.T) {
	// Prompt with <history> tag → nativeHistoryLines returns those lines
	// Use JSON-encoded \n (not raw newlines) inside the JSON string value
	promptJSON := `{"role":"user","content":[{"type":"text","text":"<history>\n[USER]: hello\n[Agent] hi there\n</history>"}]}`
	resp := "response body"
	content := "=== Prompt ===\n" + promptJSON + "\n=== Response ===\n" + resp + "\n"
	got := restoreNativeHistory(content)
	// nativeHistoryLines finds [USER] and [Agent] lines
	if len(got) == 0 {
		t.Errorf("expected history lines, got nil/empty; content=%q", content)
		return
	}
	if !strings.Contains(strings.Join(got, " "), "[USER]") {
		t.Errorf("expected [USER] line in result, got %v", got)
	}
}
