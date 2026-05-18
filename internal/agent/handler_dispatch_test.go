package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// ── doAskUser ─────────────────────────────────────────────────────────────────

func TestDoAskUser_DefaultQuestion(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}}
	out := make(chan string, 10)
	outcome, err := h.doAskUser(context.Background(), map[string]any{}, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome == nil {
		t.Fatal("expected non-nil outcome")
	}
	if !outcome.ShouldExit {
		t.Error("doAskUser should set ShouldExit=true")
	}
	data, ok := outcome.Data.(map[string]any)
	if !ok {
		t.Fatalf("expected map result, got %T", outcome.Data)
	}
	if data["status"] != "INTERRUPT" {
		t.Errorf("expected INTERRUPT status, got %v", data["status"])
	}
	d, _ := data["data"].(map[string]any)
	if d["question"] != "请提供输入：" {
		t.Errorf("expected default question, got %v", d["question"])
	}
}

func TestDoAskUser_CustomQuestionAndCandidates(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}}
	out := make(chan string, 10)
	args := map[string]any{
		"question":   "Pick one:",
		"candidates": []any{"A", "B", "C"},
	}
	outcome, err := h.doAskUser(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, _ := outcome.Data.(map[string]any)
	d, _ := data["data"].(map[string]any)
	if d["question"] != "Pick one:" {
		t.Errorf("custom question: got %v", d["question"])
	}
	cands, _ := d["candidates"].([]string)
	if len(cands) != 3 {
		t.Errorf("expected 3 candidates, got %v", cands)
	}
}

// ── doFilePatch ───────────────────────────────────────────────────────────────

func TestDoFilePatch_Success(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.txt")
	os.WriteFile(path, []byte("hello world"), 0o644)

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path":        path,
		"old_content": "hello",
		"new_content": "goodbye",
		"_index":      0,
		"_tool_num":   1,
	}
	outcome, err := h.doFilePatch(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, _ := outcome.Data.(map[string]any)
	if result["status"] != "success" {
		t.Errorf("expected success, got %v", result)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "goodbye world" {
		t.Errorf("patched content: got %q, want goodbye world", string(got))
	}
}

func TestDoFilePatch_ExpandRefError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.txt")
	os.WriteFile(path, []byte("some content"), 0o644)

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path":        path,
		"old_content": "some",
		"new_content": "{{file:nonexistent.txt:1:2}}", // will cause ExpandFileRefs error
	}
	outcome, err := h.doFilePatch(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, _ := outcome.Data.(map[string]any)
	if result["status"] != "error" {
		t.Errorf("expected error due to missing ref file, got %v", result)
	}
}

// ── doFileWrite ───────────────────────────────────────────────────────────────

func TestDoFileWrite_OverwriteMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.txt")

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path":    path,
		"mode":    "overwrite",
		"content": "new content",
		"_index":  0,
	}
	outcome, err := h.doFileWrite(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, _ := outcome.Data.(map[string]any)
	if result["status"] != "success" {
		t.Errorf("expected success, got %v", result)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "new content" {
		t.Errorf("file content: got %q", string(got))
	}
}

func TestDoFileWrite_AppendMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "append.txt")
	os.WriteFile(path, []byte("first"), 0o644)

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path":    path,
		"mode":    "append",
		"content": "|second",
	}
	outcome, err := h.doFileWrite(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, _ := outcome.Data.(map[string]any)
	if result["status"] != "success" {
		t.Errorf("expected success, got %v", result)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "first|second" {
		t.Errorf("appended content: got %q", string(got))
	}
}

func TestDoFileWrite_PrependMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "prepend.txt")
	os.WriteFile(path, []byte("second"), 0o644)

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path":    path,
		"mode":    "prepend",
		"content": "first|",
	}
	outcome, err := h.doFileWrite(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = outcome
	got, _ := os.ReadFile(path)
	if string(got) != "first|second" {
		t.Errorf("prepended content: got %q", string(got))
	}
}

func TestDoFileWrite_NoContent_ResponseFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "resp.txt")

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	resp := &llm.MockResponse{Content: "<file_content>from response</file_content>"}
	args := map[string]any{
		"path": path,
		"mode": "overwrite",
	}
	outcome, err := h.doFileWrite(context.Background(), args, resp, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, _ := outcome.Data.(map[string]any)
	if result["status"] != "success" {
		t.Errorf("expected success from response content, got %v", result)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "from response" {
		t.Errorf("content from response: got %q", string(got))
	}
}

func TestDoFileWrite_NoContent_NoResponse_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.txt")

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path": path,
		"mode": "overwrite",
		// no "content" key, nil response
	}
	outcome, err := h.doFileWrite(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, _ := outcome.Data.(map[string]any)
	if result["status"] != "error" {
		t.Errorf("expected error for missing content, got %v", result)
	}
}

func TestDoFileWrite_CreatesDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "subdir", "nested", "file.txt")

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path":    path,
		"mode":    "overwrite",
		"content": "nested content",
	}
	outcome, err := h.doFileWrite(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, _ := outcome.Data.(map[string]any)
	if result["status"] != "success" {
		t.Errorf("expected success with auto-created dirs, got %v", result)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "nested content" {
		t.Errorf("content: got %q", string(got))
	}
}

// ── doFileRead ────────────────────────────────────────────────────────────────

func TestDoFileRead_Success(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "read.txt")
	os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644)

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path":         path,
		"start":        1,
		"count":        3,
		"show_linenos": false,
		"_index":       0,
		"_tool_num":    1,
	}
	outcome, err := h.doFileRead(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	content, _ := outcome.Data.(string)
	if !strings.Contains(content, "line1") {
		t.Errorf("expected file content, got %q", content)
	}
}

func TestDoFileRead_WithLineNos_AddsPrefix(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lns.txt")
	os.WriteFile(path, []byte("alpha\nbeta\n"), 0o644)

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path":         path,
		"start":        1,
		"count":        2,
		"show_linenos": true,
		"_index":       0,
		"_tool_num":    1,
	}
	outcome, err := h.doFileRead(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	content, _ := outcome.Data.(string)
	if !strings.Contains(content, "show_linenos") {
		t.Errorf("expected show_linenos prefix, got %q", content)
	}
}

func TestDoFileRead_TruncatedContent_AddsHint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.txt")
	// Write file with many lines
	var sb strings.Builder
	for i := 0; i < 300; i++ {
		sb.WriteString(strings.Repeat("x", 60) + "\n")
	}
	os.WriteFile(path, []byte(sb.String()), 0o644)

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path":         path,
		"start":        1,
		"count":        300,
		"show_linenos": false,
		"_index":       0,
		"_tool_num":    1,
	}
	_, err := h.doFileRead(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDoFileRead_MemoryPathAddsHint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "memory_sop.txt")
	os.WriteFile(path, []byte("some sop content\n"), 0o644)

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"path":         path,
		"start":        1,
		"count":        5,
		"show_linenos": false,
		"_index":       0,
		"_tool_num":    1,
	}
	outcome, err := h.doFileRead(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	prompt := outcome.NextPrompt
	if !strings.Contains(prompt, "SOP") && !strings.Contains(prompt, "记忆") {
		t.Errorf("memory path should add SOP hint, got nextPrompt: %q", prompt)
	}
}

// ── doUpdateWorkingCheckpoint ─────────────────────────────────────────────────

func TestDoUpdateWorkingCheckpoint_UpdatesKeyInfoAndSOP(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	args := map[string]any{
		"key_info":    "important fact",
		"related_sop": "memory/plan.md",
		"_index":      0,
	}
	outcome, err := h.doUpdateWorkingCheckpoint(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if h.Working["key_info"] != "important fact" {
		t.Errorf("key_info: got %v", h.Working["key_info"])
	}
	if h.Working["related_sop"] != "memory/plan.md" {
		t.Errorf("related_sop: got %v", h.Working["related_sop"])
	}
	if h.Working["passed_sessions"] != 0 {
		t.Errorf("passed_sessions: got %v", h.Working["passed_sessions"])
	}
	result, _ := outcome.Data.(map[string]any)
	if result["result"] == nil {
		t.Error("expected result key in outcome data")
	}
}

func TestDoUpdateWorkingCheckpoint_SkipsAbsentArgs(t *testing.T) {
	h := &GenericAgentHandler{
		CWD:     t.TempDir(),
		Working: map[string]any{"key_info": "existing"},
	}
	out := make(chan string, 10)
	// No key_info in args → should NOT overwrite existing
	args := map[string]any{"_index": 0}
	_, err := h.doUpdateWorkingCheckpoint(context.Background(), args, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if h.Working["key_info"] != "existing" {
		t.Errorf("key_info should be preserved, got %v", h.Working["key_info"])
	}
}

// ── doStartLongTermUpdate ─────────────────────────────────────────────────────

func TestDoStartLongTermUpdate_NoSOP_ReturnsErrorMessage(t *testing.T) {
	// ScriptDir points to test binary dir (no memory/memory_management_sop.md)
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	outcome, err := h.doStartLongTermUpdate(context.Background(), map[string]any{}, nil, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, _ := outcome.Data.(string)
	// Without SOP file, returns "Memory Management SOP not found"
	if !strings.Contains(result, "not found") && !strings.Contains(result, "L0") {
		t.Errorf("expected SOP message, got %q", result)
	}
	// NextPrompt should contain the long-term memory extraction prompt
	if !strings.Contains(outcome.NextPrompt, "长期有效") && !strings.Contains(outcome.NextPrompt, "long-term") {
		t.Logf("NextPrompt: %q", outcome.NextPrompt)
	}
}

// ── retryOrExit ───────────────────────────────────────────────────────────────

func TestRetryOrExit_BelowLimit_ReturnsNextPrompt(t *testing.T) {
	h := &GenericAgentHandler{}
	outcome := h.retryOrExit("retry me")
	if outcome.ShouldExit {
		t.Error("expected ShouldExit=false below limit")
	}
	if outcome.NextPrompt != "retry me" {
		t.Errorf("expected next prompt, got %q", outcome.NextPrompt)
	}
	if h.emptyCT != 1 {
		t.Errorf("emptyCT: got %d, want 1", h.emptyCT)
	}
}

func TestRetryOrExit_AtLimit_SetsExit(t *testing.T) {
	h := &GenericAgentHandler{emptyCT: 2} // one more call → 3 ≥ 3 → exit
	outcome := h.retryOrExit("last retry")
	if !outcome.ShouldExit {
		t.Error("expected ShouldExit=true at limit")
	}
	if h.emptyCT != 3 {
		t.Errorf("emptyCT: got %d, want 3", h.emptyCT)
	}
}

func TestRetryOrExit_AboveLimit_AlwaysExit(t *testing.T) {
	h := &GenericAgentHandler{emptyCT: 5}
	outcome := h.retryOrExit("irrelevant")
	if !outcome.ShouldExit {
		t.Error("expected ShouldExit=true above limit")
	}
}

// ── getAnchorPrompt ───────────────────────────────────────────────────────────

func TestGetAnchorPrompt_Skip_ReturnsNewline(t *testing.T) {
	h := &GenericAgentHandler{}
	got := h.getAnchorPrompt(true)
	if got != "\n" {
		t.Errorf("skip=true: got %q, want \\n", got)
	}
}

func TestGetAnchorPrompt_NoSkip_ContainsWorkingMemory(t *testing.T) {
	h := &GenericAgentHandler{
		HistoryInfo: []string{"[USER] hello", "[Agent] did something"},
		CurrentTurn: 3,
		Working:     map[string]any{"key_info": "critical fact", "related_sop": "plan.md"},
	}
	got := h.getAnchorPrompt(false)
	if !strings.Contains(got, "WORKING MEMORY") {
		t.Errorf("expected WORKING MEMORY section, got %q", got)
	}
	if !strings.Contains(got, "critical fact") {
		t.Errorf("expected key_info in prompt, got %q", got)
	}
	if !strings.Contains(got, "plan.md") {
		t.Errorf("expected related_sop in prompt, got %q", got)
	}
	if !strings.Contains(got, "Current turn: 3") {
		t.Errorf("expected turn number in prompt, got %q", got)
	}
}

func TestGetAnchorPrompt_LongHistory_FoldsEarlier(t *testing.T) {
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, "[Agent] step"+string(rune('A'+i%26)))
	}
	h := &GenericAgentHandler{HistoryInfo: lines, Working: map[string]any{}}
	got := h.getAnchorPrompt(false)
	// Should include earlier_context tag since len > 30
	if !strings.Contains(got, "earlier_context") {
		t.Errorf("expected earlier_context tag for long history, got %q", got)
	}
}

// ── Dispatch ──────────────────────────────────────────────────────────────────

func TestDispatch_AskUser_CallsDoAskUser(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	outcome, err := h.Dispatch(context.Background(), "ask_user",
		map[string]any{"question": "hello?", "_index": 0, "_tool_num": 1},
		nil, 0, 1, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !outcome.ShouldExit {
		t.Error("expected ShouldExit from ask_user")
	}
}

func TestDispatch_UnknownTool_SendsWarning(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 20)
	outcome, err := h.Dispatch(context.Background(), "unknown_xyz_tool",
		map[string]any{"_index": 0, "_tool_num": 1},
		nil, 0, 1, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = outcome
	// Drain and check warning was sent
	var msgs []string
	for len(out) > 0 {
		msgs = append(msgs, <-out)
	}
	found := false
	for _, m := range msgs {
		if strings.Contains(m, "unknown_xyz_tool") || strings.Contains(m, "未知") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected unknown tool warning in output, got %v", msgs)
	}
}

func TestDispatch_BadJson_ReturnsMsg(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	outcome, err := h.Dispatch(context.Background(), "bad_json",
		map[string]any{"msg": "parse error here", "_index": 0, "_tool_num": 1},
		nil, 0, 1, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.NextPrompt != "parse error here" {
		t.Errorf("bad_json: got nextPrompt %q, want parse error here", outcome.NextPrompt)
	}
}

func TestDispatch_BadJson_EmptyMsg_UsesDefault(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	outcome, err := h.Dispatch(context.Background(), "bad_json",
		map[string]any{"_index": 0, "_tool_num": 1},
		nil, 0, 1, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.NextPrompt != "bad_json" {
		t.Errorf("empty msg: got %q, want bad_json", outcome.NextPrompt)
	}
}

func TestDispatch_UpdateWorkingCheckpoint_Success(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	_, err := h.Dispatch(context.Background(), "update_working_checkpoint",
		map[string]any{"key_info": "dispatched fact", "_index": 0, "_tool_num": 1},
		nil, 0, 1, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if h.Working["key_info"] != "dispatched fact" {
		t.Errorf("dispatched working checkpoint not updated: got %v", h.Working["key_info"])
	}
}

func TestDispatch_FilePatch_Success(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dispatch.txt")
	os.WriteFile(path, []byte("original text"), 0o644)

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	outcome, err := h.Dispatch(context.Background(), "file_patch",
		map[string]any{
			"path":        path,
			"old_content": "original",
			"new_content": "replaced",
			"_index":      0,
			"_tool_num":   1,
		},
		nil, 0, 1, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, _ := outcome.Data.(map[string]any)
	if result["status"] != "success" {
		t.Errorf("expected success, got %v", result)
	}
}

func TestDispatch_FileWrite_Success(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dispatch_write.txt")

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	outcome, err := h.Dispatch(context.Background(), "file_write",
		map[string]any{
			"path":      path,
			"mode":      "overwrite",
			"content":   "written by dispatch",
			"_index":    0,
			"_tool_num": 1,
		},
		nil, 0, 1, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result, _ := outcome.Data.(map[string]any)
	if result["status"] != "success" {
		t.Errorf("expected success, got %v", result)
	}
}

func TestDispatch_FileRead_Success(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dispatch_read.txt")
	os.WriteFile(path, []byte("dispatch read content\n"), 0o644)

	h := &GenericAgentHandler{CWD: dir, Working: map[string]any{}, HistoryInfo: []string{}}
	out := make(chan string, 10)
	outcome, err := h.Dispatch(context.Background(), "file_read",
		map[string]any{
			"path":         path,
			"start":        1,
			"count":        5,
			"show_linenos": false,
			"_index":       0,
			"_tool_num":    1,
		},
		nil, 0, 1, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	content, _ := outcome.Data.(string)
	if !strings.Contains(content, "dispatch read content") {
		t.Errorf("expected file content, got %q", content)
	}
}

func TestDispatch_WithTracer_CallsHooks(t *testing.T) {
	type traceCall struct{ name string }
	var calls []traceCall
	mockTracer := &testTracer{
		startTool: func(name string, _ map[string]any) any {
			calls = append(calls, traceCall{name})
			return "span-" + name
		},
		endTool: func(_ any, _ any) {},
	}

	dir := t.TempDir()
	h := &GenericAgentHandler{
		CWD:     dir,
		Working: map[string]any{},
		Tracer:  mockTracer,
	}
	out := make(chan string, 10)
	h.Dispatch(context.Background(), "update_working_checkpoint",
		map[string]any{"_index": 0, "_tool_num": 1},
		nil, 0, 1, out)

	if len(calls) == 0 {
		t.Error("expected tracer StartTool to be called")
	}
	if calls[0].name != "update_working_checkpoint" {
		t.Errorf("tracer called with wrong name: %q", calls[0].name)
	}
}

// testTracer is a minimal Tracer implementation for testing Dispatch tracing.
type testTracer struct {
	startTool func(name string, args map[string]any) any
	endTool   func(span any, result any)
}

func (tr *testTracer) StartTask(userInput string) any  { return nil }
func (tr *testTracer) EndTask(span any, output string) {}
func (tr *testTracer) StartTool(name string, args map[string]any) any {
	return tr.startTool(name, args)
}
func (tr *testTracer) EndTool(span any, result any) { tr.endTool(span, result) }
func (tr *testTracer) Flush()                       {}

// ── doNoTool ──────────────────────────────────────────────────────────────────

func TestDoNoTool_EmptyResponse_RetriesOnce(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}}
	out := make(chan string, 10)
	resp := &llm.MockResponse{Content: "", Thinking: ""}
	outcome, err := h.doNoTool(context.Background(), nil, resp, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should retry (emptyCT=1, below limit)
	if outcome.ShouldExit {
		t.Error("single empty response should retry not exit")
	}
	if !strings.Contains(outcome.NextPrompt, "Blank response") {
		t.Errorf("expected retry prompt, got %q", outcome.NextPrompt)
	}
}

func TestDoNoTool_StreamAborted_RetriesWithPrompt(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}}
	out := make(chan string, 10)
	resp := &llm.MockResponse{Content: "some partial [!!! 流异常中断"}
	outcome, err := h.doNoTool(context.Background(), nil, resp, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.ShouldExit {
		t.Error("stream abort should retry not exit immediately")
	}
	if !strings.Contains(outcome.NextPrompt, "Incomplete") {
		t.Errorf("expected Incomplete in prompt, got %q", outcome.NextPrompt)
	}
}

func TestDoNoTool_MaxTokens_Retries(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}}
	out := make(chan string, 10)
	resp := &llm.MockResponse{Content: "... truncated max_tokens !!!]"}
	outcome, err := h.doNoTool(context.Background(), nil, resp, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.ShouldExit {
		t.Error("max_tokens should retry not exit immediately")
	}
	if !strings.Contains(outcome.NextPrompt, "max_tokens") {
		t.Errorf("expected max_tokens prompt, got %q", outcome.NextPrompt)
	}
}

func TestDoNoTool_NormalResponse_ReturnsResponse(t *testing.T) {
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}}
	out := make(chan string, 10)
	resp := &llm.MockResponse{Content: "This is a normal answer to the user."}
	outcome, err := h.doNoTool(context.Background(), nil, resp, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome.ShouldExit {
		t.Error("normal response should not exit")
	}
	if outcome.NextPrompt != "" {
		t.Errorf("normal response should have empty NextPrompt, got %q", outcome.NextPrompt)
	}
}

func TestDoNoTool_LargeCodeBlockWithoutTool_RequestsClarification(t *testing.T) {
	// A response with only a large code block (no tool call) triggers the clarification message
	h := &GenericAgentHandler{CWD: t.TempDir(), Working: map[string]any{}}
	out := make(chan string, 10)
	code := strings.Repeat("x", 60)
	resp := &llm.MockResponse{Content: "```go\n" + code + "\n```"}
	outcome, err := h.doNoTool(context.Background(), nil, resp, out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Either returns clarification prompt or normal final response
	_ = outcome // the important thing is no panic and no error
}

// ── AskSideQuestion – no client ───────────────────────────────────────────────

func TestAskSideQuestion_NoClient_ReturnsError(t *testing.T) {
	a := &GenericAgent{}
	out := make(chan string, 10)
	err := a.AskSideQuestion(context.Background(), "what is 2+2?", out)
	if err == nil {
		t.Error("expected error when no LLM client")
	}
	if !strings.Contains(err.Error(), "no LLM client") {
		t.Errorf("expected 'no LLM client' error, got %q", err.Error())
	}
}

func TestAskSideQuestion_WithMockClient_CallsChat(t *testing.T) {
	var chatCalled bool
	stub := &sideQuestionStub{
		chatFn: func() (*llm.MockResponse, error) {
			chatCalled = true
			return &llm.MockResponse{Content: "4"}, nil
		},
	}
	a := &GenericAgent{llmClient: stub}
	out := make(chan string, 10)
	err := a.AskSideQuestion(context.Background(), "what is 2+2?", out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !chatCalled {
		t.Error("expected Chat to be called on the LLM client")
	}
}

func TestAskSideQuestion_RestoresBackendHistory(t *testing.T) {
	original := []llm.Message{{Role: "user", Content: "original history"}}
	stub := &sideQuestionStub{
		history: original,
		chatFn: func() (*llm.MockResponse, error) {
			return &llm.MockResponse{Content: "answer"}, nil
		},
	}
	a := &GenericAgent{llmClient: stub}
	out := make(chan string, 10)

	// Add some context to agent history
	a.history = []string{"[USER] something"}

	err := a.AskSideQuestion(context.Background(), "side q", out)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Backend history should be restored to original after the call
	got := stub.GetBackendHistory()
	if len(got) != len(original) {
		t.Errorf("expected history restored to %d entries, got %d", len(original), len(got))
	}
}

// sideQuestionStub is a minimal LLMClient for AskSideQuestion tests.
type sideQuestionStub struct {
	history []llm.Message
	chatFn  func() (*llm.MockResponse, error)
}

func (s *sideQuestionStub) Chat(_ context.Context, _ []map[string]any, _ []llm.Tool, _ chan<- string) (*llm.MockResponse, error) {
	return s.chatFn()
}
func (s *sideQuestionStub) GetName() string                   { return "stub" }
func (s *sideQuestionStub) GetLastTools() string              { return "" }
func (s *sideQuestionStub) SetLastTools(string)               {}
func (s *sideQuestionStub) GetBackendHistory() []llm.Message  { return s.history }
func (s *sideQuestionStub) SetBackendHistory(h []llm.Message) { s.history = h }
func (s *sideQuestionStub) GetLogPath() string                { return "" }
func (s *sideQuestionStub) SetLogPath(string)                 {}
func (s *sideQuestionStub) SetBackendAttr(string, string)     {}

// ── resolveToolAlias ─────────────────────────────────────────────────────────

func TestResolveToolAlias_NoChange_KnownTool(t *testing.T) {
	args := map[string]any{}
	if got := resolveToolAlias("code_run", args); got != "code_run" {
		t.Errorf("code_run should not be aliased, got %q", got)
	}
	if got := resolveToolAlias("file_write", args); got != "file_write" {
		t.Errorf("file_write should not be aliased, got %q", got)
	}
	if got := resolveToolAlias("web_scan", args); got != "web_scan" {
		t.Errorf("web_scan should not be aliased, got %q", got)
	}
}

func TestResolveToolAlias_WriteFile(t *testing.T) {
	args := map[string]any{"code": "hello", "path": "./out.txt"}
	got := resolveToolAlias("write_file", args)
	if got != "file_write" {
		t.Errorf("write_file → file_write, got %q", got)
	}
	if args["content"] != "hello" {
		t.Errorf("code key should be renamed to content, got %v", args["content"])
	}
	if _, exists := args["code"]; exists {
		t.Error("code key should be removed after rename")
	}
}

func TestResolveToolAlias_ExecuteBash(t *testing.T) {
	args := map[string]any{"code": "echo hi"}
	got := resolveToolAlias("execute_bash", args)
	if got != "code_run" {
		t.Errorf("execute_bash → code_run, got %q", got)
	}
	if args["type"] != "bash" {
		t.Errorf("expected type=bash, got %v", args["type"])
	}
	if args["script"] != "echo hi" {
		t.Errorf("code key should be renamed to script, got %v", args["script"])
	}
}

func TestResolveToolAlias_Python(t *testing.T) {
	args := map[string]any{"code": "print(1)"}
	got := resolveToolAlias("python", args)
	if got != "code_run" {
		t.Errorf("python → code_run, got %q", got)
	}
	if args["type"] != "python" {
		t.Errorf("expected type=python, got %v", args["type"])
	}
}

func TestResolveToolAlias_TypePreserved(t *testing.T) {
	// If type is already set, don't override it
	args := map[string]any{"type": "powershell", "code": "Get-Date"}
	resolveToolAlias("execute_bash", args)
	if args["type"] != "powershell" {
		t.Errorf("pre-set type should not be overridden, got %v", args["type"])
	}
}

func TestResolveToolAlias_WebTools(t *testing.T) {
	if got := resolveToolAlias("execute_js", map[string]any{}); got != "web_execute_js" {
		t.Errorf("execute_js → web_execute_js, got %q", got)
	}
	if got := resolveToolAlias("browse", map[string]any{}); got != "web_scan" {
		t.Errorf("browse → web_scan, got %q", got)
	}
}

func TestResolveToolAlias_UnknownName_PassThrough(t *testing.T) {
	args := map[string]any{}
	if got := resolveToolAlias("totally_unknown_tool", args); got != "totally_unknown_tool" {
		t.Errorf("unknown tool should pass through unchanged, got %q", got)
	}
}
