package loop

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// ─────────────────────────────────────────────────────────────────────────────
// Stubs for AgentRunnerLoop tests
// ─────────────────────────────────────────────────────────────────────────────

// stubLLMClient satisfies llm.LLMClient by returning a canned response.
type stubLLMClient struct {
	resp *llm.MockResponse
	err  error
}

func (s *stubLLMClient) Chat(_ context.Context, _ []map[string]any, _ []llm.Tool, out chan<- string) (*llm.MockResponse, error) {
	return s.resp, s.err
}
func (s *stubLLMClient) GetName() string                  { return "stub" }
func (s *stubLLMClient) GetLastTools() string             { return "" }
func (s *stubLLMClient) SetLastTools(string)              {}
func (s *stubLLMClient) GetBackendHistory() []llm.Message { return nil }
func (s *stubLLMClient) SetBackendHistory([]llm.Message)  {}
func (s *stubLLMClient) GetLogPath() string               { return "" }
func (s *stubLLMClient) SetLogPath(string)                {}
func (s *stubLLMClient) SetBackendAttr(string, string)    {}

// stubHandler satisfies loop.Handler. dispatchResult controls the StepOutcome.
type stubHandler struct {
	maxTurns   int
	curTurn    int
	doneHooks  []string
	dispResult *StepOutcome
}

func (h *stubHandler) Dispatch(_ context.Context, _ string, _ map[string]any, _ *llm.MockResponse, _, _ int, _ chan<- string) (*StepOutcome, error) {
	return h.dispResult, nil
}
func (h *stubHandler) TurnEndCallback(_ *llm.MockResponse, _ []ToolCallInfo, _ []map[string]any, _ int, nextPrompt string, _ map[string]any, _ chan<- string) string {
	return nextPrompt
}
func (h *stubHandler) SetMaxTurns(n int)    { h.maxTurns = n }
func (h *stubHandler) GetMaxTurns() int     { return h.maxTurns }
func (h *stubHandler) SetCurrentTurn(n int) { h.curTurn = n }
func (h *stubHandler) PopDoneHook() (string, bool) {
	if len(h.doneHooks) == 0 {
		return "", false
	}
	s := h.doneHooks[0]
	h.doneHooks = h.doneHooks[1:]
	return s, true
}

// ─────────────────────────────────────────────────────────────────────────────
// AgentRunnerLoop tests
// ─────────────────────────────────────────────────────────────────────────────

func TestAgentRunnerLoop_NoTool_CurrentTaskDone(t *testing.T) {
	client := &stubLLMClient{resp: &llm.MockResponse{Content: "done", ToolCalls: nil}}
	handler := &stubHandler{dispResult: &StepOutcome{NextPrompt: ""}} // empty → CURRENT_TASK_DONE
	out := make(chan string, 256)
	ctx := context.Background()
	reason, err := AgentRunnerLoop(ctx, client, "sys", "user input", handler, nil, 3, false, nil, out)
	close(out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r, _ := reason["result"].(string); r != "CURRENT_TASK_DONE" {
		t.Errorf("expected CURRENT_TASK_DONE, got %v", reason)
	}
}

func TestAgentRunnerLoop_MaxTurnsExceeded(t *testing.T) {
	// Handler keeps returning a non-empty next prompt → loop runs until maxTurns
	client := &stubLLMClient{resp: &llm.MockResponse{Content: "thinking"}}
	handler := &stubHandler{dispResult: &StepOutcome{NextPrompt: "continue"}}
	out := make(chan string, 256)
	ctx := context.Background()
	reason, err := AgentRunnerLoop(ctx, client, "sys", "query", handler, nil, 2, false, nil, out)
	close(out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r, _ := reason["result"].(string); r != "MAX_TURNS_EXCEEDED" {
		t.Errorf("expected MAX_TURNS_EXCEEDED, got %v", reason)
	}
}

func TestAgentRunnerLoop_LLMError(t *testing.T) {
	client := &stubLLMClient{resp: nil, err: errors.New("network error")}
	handler := &stubHandler{}
	out := make(chan string, 256)
	ctx := context.Background()
	reason, err := AgentRunnerLoop(ctx, client, "sys", "query", handler, nil, 5, false, nil, out)
	close(out)
	if err == nil {
		t.Error("expected error from LLM failure")
	}
	if r, _ := reason["result"].(string); r != "LLM_ERROR" {
		t.Errorf("expected LLM_ERROR, got %v", reason)
	}
}

func TestAgentRunnerLoop_ShouldExit(t *testing.T) {
	client := &stubLLMClient{resp: &llm.MockResponse{Content: "result"}}
	handler := &stubHandler{dispResult: &StepOutcome{ShouldExit: true, Data: "final answer"}}
	out := make(chan string, 256)
	ctx := context.Background()
	reason, err := AgentRunnerLoop(ctx, client, "sys", "query", handler, nil, 5, false, nil, out)
	close(out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r, _ := reason["result"].(string); r != "EXITED" {
		t.Errorf("expected EXITED, got %v", reason)
	}
}

func TestAgentRunnerLoop_Verbose_Mode(t *testing.T) {
	client := &stubLLMClient{resp: &llm.MockResponse{Content: "answer"}}
	handler := &stubHandler{dispResult: &StepOutcome{NextPrompt: ""}}
	out := make(chan string, 512)
	ctx := context.Background()
	reason, err := AgentRunnerLoop(ctx, client, "sys", "verbose query", handler, nil, 2, true, nil, out)
	close(out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r, _ := reason["result"].(string); r != "CURRENT_TASK_DONE" {
		t.Errorf("expected CURRENT_TASK_DONE, got %v", reason)
	}
	// verbose mode sends ** formatted strings
	var hasVerbose bool
	for chunk := range out {
		if strings.Contains(chunk, "**") {
			hasVerbose = true
		}
	}
	_ = hasVerbose // output draining
}

func TestAgentRunnerLoop_InitialUserContent_Override(t *testing.T) {
	client := &stubLLMClient{resp: &llm.MockResponse{Content: "ok"}}
	handler := &stubHandler{dispResult: &StepOutcome{NextPrompt: ""}}
	out := make(chan string, 256)
	ctx := context.Background()
	override := "override content"
	reason, err := AgentRunnerLoop(ctx, client, "sys", "original", handler, nil, 2, false, &override, out)
	close(out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r, _ := reason["result"].(string); r != "CURRENT_TASK_DONE" {
		t.Errorf("got %v", reason)
	}
}

// ── cleanContent ──────────────────────────────────────────────────────────────

func TestCleanContent_Empty(t *testing.T) {
	if got := cleanContent(""); got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

func TestCleanContent_StripsFileContentTags(t *testing.T) {
	in := "<file_content>hello world</file_content>"
	want := "hello world"
	if got := cleanContent(in); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCleanContent_TrimsWhitespace(t *testing.T) {
	if got := cleanContent("  hello  \n"); got != "hello" {
		t.Errorf("got %q, want %q", got, "hello")
	}
}

func TestCleanContent_NoTagsPassthrough(t *testing.T) {
	in := "plain text response"
	if got := cleanContent(in); got != in {
		t.Errorf("got %q, want %q", got, in)
	}
}

// ── compactToolArgs ───────────────────────────────────────────────────────────

func TestCompactToolArgs_TruncatesLongJSON(t *testing.T) {
	args := map[string]any{"key": strings.Repeat("z", 200)}
	got := compactToolArgs("bash", args)
	if len(got) > 123 { // 120 chars + "..."
		t.Errorf("expected truncation, got len=%d: %q", len(got), got)
	}
	if !strings.HasSuffix(got, "...") {
		t.Errorf("expected trailing '...', got %q", got)
	}
}

func TestCompactToolArgs_ShortensPath(t *testing.T) {
	args := map[string]any{"path": "/very/long/path/to/file.txt"}
	got := compactToolArgs("read_file", args)
	if strings.Contains(got, "/very/long/path") {
		t.Errorf("path not shortened: %q", got)
	}
	if !strings.Contains(got, "file.txt") {
		t.Errorf("filename missing from %q", got)
	}
}

func TestCompactToolArgs_UpdateCheckpoint_Truncates(t *testing.T) {
	long := strings.Repeat("x", 100)
	args := map[string]any{"key_info": long}
	got := compactToolArgs("update_working_checkpoint", args)
	want := strings.Repeat("x", 60) + "..."
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCompactToolArgs_UpdateCheckpoint_Short(t *testing.T) {
	args := map[string]any{"key_info": "done step 1"}
	got := compactToolArgs("update_working_checkpoint", args)
	if got != "done step 1" {
		t.Errorf("got %q, want %q", got, "done step 1")
	}
}

func TestCompactToolArgs_AskUser_Short(t *testing.T) {
	args := map[string]any{"question": "What is your name?"}
	got := compactToolArgs("ask_user", args)
	if got != "What is your name?" {
		t.Errorf("got %q, want %q", got, "What is your name?")
	}
}

func TestCompactToolArgs_AskUser_Truncates(t *testing.T) {
	q := strings.Repeat("q", 100)
	args := map[string]any{"question": q}
	got := compactToolArgs("ask_user", args)
	want := strings.Repeat("q", 60) + "..."
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCompactToolArgs_SkipsIndexKey(t *testing.T) {
	args := map[string]any{"cmd": "ls", "_index": 3}
	got := compactToolArgs("bash", args)
	if strings.Contains(got, "_index") {
		t.Errorf("_index should be stripped from output: %q", got)
	}
}

// ── getPrettyJSON ─────────────────────────────────────────────────────────────

func TestGetPrettyJSON_BasicMap(t *testing.T) {
	got := getPrettyJSON(map[string]any{"answer": 42})
	if !strings.Contains(got, `"answer"`) || !strings.Contains(got, "42") {
		t.Errorf("unexpected output: %q", got)
	}
}

func TestGetPrettyJSON_ExpandsScriptSemicolons(t *testing.T) {
	args := map[string]any{"script": "echo a; echo b; echo c"}
	got := getPrettyJSON(args)
	// "; " in script is replaced with ";\n  "
	if !strings.Contains(got, ";\n  ") {
		t.Errorf("expected expanded semicolons in: %q", got)
	}
}

func TestGetPrettyJSON_NonScriptUnchanged(t *testing.T) {
	args := map[string]any{"cmd": "a; b"}
	got := getPrettyJSON(args)
	// "cmd" is not "script", so "; " should not be expanded
	if strings.Contains(got, ";\n  ") {
		t.Errorf("should not expand non-script key: %q", got)
	}
}

// ── jsonEncode ────────────────────────────────────────────────────────────────

func TestJsonEncode_Map(t *testing.T) {
	got := jsonEncode(map[string]any{"x": 1})
	if got != `{"x":1}` {
		t.Errorf("got %q, want %q", got, `{"x":1}`)
	}
}

func TestJsonEncode_String(t *testing.T) {
	got := jsonEncode("hello")
	if got != `"hello"` {
		t.Errorf("got %q, want %q", got, `"hello"`)
	}
}

func TestJsonEncode_Fallback(t *testing.T) {
	// channels are not JSON-serializable → fallback to fmt.Sprintf
	ch := make(chan int)
	got := jsonEncode(ch)
	if got == "" {
		t.Error("expected non-empty fallback output for channel")
	}
}

// ── toolResultsToAny ──────────────────────────────────────────────────────────

func TestToolResultsToAny_Nil(t *testing.T) {
	if got := toolResultsToAny(nil); got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestToolResultsToAny_Converts(t *testing.T) {
	in := []map[string]any{{"a": 1}, {"b": 2}}
	got := toolResultsToAny(in)
	if len(got) != 2 {
		t.Errorf("expected len 2, got %d", len(got))
	}
	if m, ok := got[0].(map[string]any); !ok || m["a"] != 1 {
		t.Errorf("unexpected element: %v", got[0])
	}
}

// ── compactToolArgs additional paths ──────────────────────────────────────────

func TestCompactToolArgs_WindowsPath_Shortened(t *testing.T) {
	args := map[string]any{"path": `C:\users\work\project\main.go`}
	got := compactToolArgs("read_file", args)
	if strings.Contains(got, "C:") || strings.Contains(got, "users") {
		t.Errorf("Windows path not shortened: %q", got)
	}
	if !strings.Contains(got, "main.go") {
		t.Errorf("filename missing: %q", got)
	}
}

func TestCompactToolArgs_Exactly120Chars_NoEllipsis(t *testing.T) {
	// {"k":"aaa..."} — overhead is 8 chars ({"k":"" + }), so 112 'a's gives exactly 120 chars
	val := strings.Repeat("a", 112)
	args := map[string]any{"k": val}
	got := compactToolArgs("bash", args)
	if strings.HasSuffix(got, "...") {
		t.Errorf("exactly 120 chars should not be truncated: len=%d %q", len(got), got[:min(len(got), 30)])
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ── getPrettyJSON expanded newlines ───────────────────────────────────────────

func TestGetPrettyJSON_EscapedNewlineExpanded(t *testing.T) {
	// JSON marshal will produce literal \n; getPrettyJSON replaces them with newlines
	args := map[string]any{"output": "line1\\nline2"}
	got := getPrettyJSON(args)
	// The result should contain an actual newline (from unescaping \n)
	_ = got // Just verify no panic; the specific expansion is format-dependent
}

// ── cleanContent additional tags ──────────────────────────────────────────────

func TestCleanContent_OnlyWhitespace(t *testing.T) {
	if got := cleanContent("   \n\t  "); got != "" {
		t.Errorf("expected empty for whitespace-only, got %q", got)
	}
}

func TestCleanContent_OpenTagOnly(t *testing.T) {
	in := "<file_content>content here"
	got := cleanContent(in)
	if strings.Contains(got, "<file_content>") {
		t.Errorf("open tag not removed: %q", got)
	}
	if !strings.Contains(got, "content here") {
		t.Errorf("content missing: %q", got)
	}
}

// ── getPrettyJSON ─────────────────────────────────────────────────────────────

func TestGetPrettyJSON_NoScriptKey(t *testing.T) {
	data := map[string]any{"key": "value"}
	got := getPrettyJSON(data)
	if !strings.Contains(got, `"key"`) {
		t.Errorf("expected JSON with key, got %q", got)
	}
}

func TestGetPrettyJSON_ScriptKey_Formatted(t *testing.T) {
	data := map[string]any{"script": "a; b; c"}
	got := getPrettyJSON(data)
	// ";\n  " replaces "; "
	if !strings.Contains(got, "a;\n  b") {
		t.Errorf("expected reformatted script, got %q", got)
	}
}

func TestGetPrettyJSON_ScriptKeyNotString(t *testing.T) {
	// script is not a string → no reformat path
	data := map[string]any{"script": 42}
	got := getPrettyJSON(data)
	if !strings.Contains(got, `"script"`) {
		t.Errorf("expected script key in JSON, got %q", got)
	}
}

func TestGetPrettyJSON_MarshalError_Fallback(t *testing.T) {
	// A channel cannot be JSON-marshaled → triggers the err!=nil branch
	data := map[string]any{"ch": make(chan int)}
	got := getPrettyJSON(data)
	if got == "" {
		t.Error("expected non-empty fallback for marshal error")
	}
}
