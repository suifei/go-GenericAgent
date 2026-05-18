package acp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
)

// ── makeTextBlock ─────────────────────────────────────────────────────────────

func TestMakeTextBlock_Structure(t *testing.T) {
	block := makeTextBlock("hello")
	if block["type"] != "text" {
		t.Errorf("type: got %q, want text", block["type"])
	}
	if block["text"] != "hello" {
		t.Errorf("text: got %q, want hello", block["text"])
	}
}

// ── makeSessionUpdate ─────────────────────────────────────────────────────────

func TestMakeSessionUpdate_Fields(t *testing.T) {
	update := map[string]any{"status": "running"}
	msg := makeSessionUpdate("sess-1", update)
	if msg["jsonrpc"] != JSONRPCVersion {
		t.Errorf("jsonrpc: got %v", msg["jsonrpc"])
	}
	if msg["method"] != "session/update" {
		t.Errorf("method: got %v", msg["method"])
	}
	params, ok := msg["params"].(map[string]any)
	if !ok {
		t.Fatal("params not a map")
	}
	if params["sessionId"] != "sess-1" {
		t.Errorf("sessionId: got %v", params["sessionId"])
	}
}

// ── compactJSON ───────────────────────────────────────────────────────────────

func TestCompactJSON_Valid(t *testing.T) {
	obj := map[string]any{"k": "v", "n": 42}
	got := compactJSON(obj)
	var out map[string]any
	if err := json.Unmarshal([]byte(got), &out); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if out["k"] != "v" {
		t.Errorf("k: got %v", out["k"])
	}
}

func TestCompactJSON_NoWhitespace(t *testing.T) {
	got := compactJSON(map[string]any{"a": "b"})
	if strings.Contains(got, " ") || strings.Contains(got, "\n") {
		t.Errorf("expected compact JSON, got: %q", got)
	}
}

// ── parseJSONRPCLine ──────────────────────────────────────────────────────────

func TestParseJSONRPCLine_Valid(t *testing.T) {
	line := `{"jsonrpc":"2.0","method":"initialize","id":1}`
	obj := parseJSONRPCLine(line)
	if obj == nil {
		t.Fatal("expected non-nil")
	}
	if obj["method"] != "initialize" {
		t.Errorf("method: got %v", obj["method"])
	}
}

func TestParseJSONRPCLine_Empty(t *testing.T) {
	if parseJSONRPCLine("") != nil {
		t.Error("expected nil for empty line")
	}
}

func TestParseJSONRPCLine_WhitespaceOnly(t *testing.T) {
	if parseJSONRPCLine("   \t  ") != nil {
		t.Error("expected nil for whitespace-only line")
	}
}

func TestParseJSONRPCLine_InvalidJSON(t *testing.T) {
	if parseJSONRPCLine("not json") != nil {
		t.Error("expected nil for invalid JSON")
	}
}

// ── contentBlocksToText ───────────────────────────────────────────────────────

func TestContentBlocksToText_TextBlock(t *testing.T) {
	blocks := []any{
		map[string]any{"type": "text", "text": "hello world"},
	}
	got := contentBlocksToText(blocks)
	if got != "hello world" {
		t.Errorf("got %q, want hello world", got)
	}
}

func TestContentBlocksToText_EmptyText_Skipped(t *testing.T) {
	blocks := []any{
		map[string]any{"type": "text", "text": ""},
		map[string]any{"type": "text", "text": "kept"},
	}
	got := contentBlocksToText(blocks)
	if got != "kept" {
		t.Errorf("got %q, want kept", got)
	}
}

func TestContentBlocksToText_ResourceLink(t *testing.T) {
	blocks := []any{
		map[string]any{
			"type": "resource_link",
			"name": "docs",
			"uri":  "https://example.com",
		},
	}
	got := contentBlocksToText(blocks)
	if !strings.Contains(got, "[ResourceLink]") || !strings.Contains(got, "docs") {
		t.Errorf("resource_link missing from: %q", got)
	}
}

func TestContentBlocksToText_Resource_WithText(t *testing.T) {
	blocks := []any{
		map[string]any{"type": "resource", "uri": "file.txt", "text": "contents"},
	}
	got := contentBlocksToText(blocks)
	if !strings.Contains(got, "[Resource]") || !strings.Contains(got, "contents") {
		t.Errorf("resource block missing from: %q", got)
	}
}

func TestContentBlocksToText_Resource_NoText(t *testing.T) {
	blocks := []any{
		map[string]any{"type": "resource", "uri": "file.txt"},
	}
	got := contentBlocksToText(blocks)
	if !strings.Contains(got, "[Resource] file.txt") {
		t.Errorf("got %q", got)
	}
}

func TestContentBlocksToText_Image_Omitted(t *testing.T) {
	blocks := []any{
		map[string]any{"type": "image", "uri": "http://img/a.png"},
	}
	got := contentBlocksToText(blocks)
	if !strings.Contains(got, "[Image omitted]") {
		t.Errorf("got %q", got)
	}
}

func TestContentBlocksToText_Unsupported(t *testing.T) {
	blocks := []any{
		map[string]any{"type": "audio"},
	}
	got := contentBlocksToText(blocks)
	if !strings.Contains(got, "[Unsupported content block") {
		t.Errorf("got %q", got)
	}
}

func TestContentBlocksToText_MultipleBlocks_JoinedWithNewlines(t *testing.T) {
	blocks := []any{
		map[string]any{"type": "text", "text": "first"},
		map[string]any{"type": "text", "text": "second"},
	}
	got := contentBlocksToText(blocks)
	if !strings.Contains(got, "first") || !strings.Contains(got, "second") {
		t.Errorf("got %q", got)
	}
	if !strings.Contains(got, "\n\n") {
		t.Errorf("expected double newline separator: %q", got)
	}
}

func TestContentBlocksToText_NotAMap_Skipped(t *testing.T) {
	blocks := []any{"not a map", 42}
	got := contentBlocksToText(blocks)
	if got != "" {
		t.Errorf("expected empty for non-map blocks, got %q", got)
	}
}

// ── jsonrpcError ──────────────────────────────────────────────────────────────

func TestJSONRPCError_Structure(t *testing.T) {
	msg := jsonrpcError(-32600, "Invalid Request", 1, nil)
	if msg["jsonrpc"] != JSONRPCVersion {
		t.Errorf("jsonrpc: got %v", msg["jsonrpc"])
	}
	errObj, ok := msg["error"].(map[string]any)
	if !ok {
		t.Fatal("error field not a map")
	}
	if errObj["message"] != "Invalid Request" {
		t.Errorf("message: got %v", errObj["message"])
	}
	if errObj["code"] != -32600 {
		t.Errorf("code: got %v", errObj["code"])
	}
	if _, hasData := errObj["data"]; hasData {
		t.Error("data should not be present when nil")
	}
}

func TestJSONRPCError_WithData(t *testing.T) {
	msg := jsonrpcError(-32600, "err", 1, "extra info")
	errObj := msg["error"].(map[string]any)
	if errObj["data"] != "extra info" {
		t.Errorf("data: got %v", errObj["data"])
	}
}

// ── jsonrpcResult ─────────────────────────────────────────────────────────────

func TestJSONRPCResult_Structure(t *testing.T) {
	msg := jsonrpcResult(42, map[string]any{"ok": true})
	if msg["jsonrpc"] != JSONRPCVersion {
		t.Errorf("jsonrpc: got %v", msg["jsonrpc"])
	}
	if msg["id"] != 42 {
		t.Errorf("id: got %v", msg["id"])
	}
	result, ok := msg["result"].(map[string]any)
	if !ok {
		t.Fatal("result not a map")
	}
	if result["ok"] != true {
		t.Error("ok field wrong")
	}
}

// ── strOr ─────────────────────────────────────────────────────────────────────

func TestStrOr_Present(t *testing.T) {
	m := map[string]any{"k": "value"}
	if got := strOr(m, "k", "def"); got != "value" {
		t.Errorf("got %q, want value", got)
	}
}

func TestStrOr_Missing(t *testing.T) {
	m := map[string]any{}
	if got := strOr(m, "k", "default"); got != "default" {
		t.Errorf("got %q, want default", got)
	}
}

func TestStrOr_WrongType(t *testing.T) {
	m := map[string]any{"k": 42}
	if got := strOr(m, "k", "fallback"); got != "fallback" {
		t.Errorf("got %q, want fallback", got)
	}
}

// ── filterEmpty ───────────────────────────────────────────────────────────────

func TestFilterEmpty_RemovesEmpty(t *testing.T) {
	got := filterEmpty([]string{"a", "", "b", "", "c"})
	if len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Errorf("got %v", got)
	}
}

func TestFilterEmpty_AllEmpty(t *testing.T) {
	got := filterEmpty([]string{"", "", ""})
	if len(got) != 0 {
		t.Errorf("expected empty, got %v", got)
	}
}

func TestFilterEmpty_NilInput(t *testing.T) {
	got := filterEmpty(nil)
	if len(got) != 0 {
		t.Errorf("expected empty, got %v", got)
	}
}

// ── min ───────────────────────────────────────────────────────────────────────

func TestMin_ReturnsSmaller(t *testing.T) {
	if got := min(3, 7); got != 3 {
		t.Errorf("got %d, want 3", got)
	}
}

func TestMin_Equal(t *testing.T) {
	if got := min(5, 5); got != 5 {
		t.Errorf("got %d, want 5", got)
	}
}

func TestMin_SecondSmaller(t *testing.T) {
	if got := min(10, 2); got != 2 {
		t.Errorf("got %d, want 2", got)
	}
}

// ── New ───────────────────────────────────────────────────────────────────────

func TestNew_CreatesNonNil(t *testing.T) {
	b := New(0)
	if b == nil {
		t.Fatal("New returned nil")
	}
	if b.sessions == nil {
		t.Error("sessions map should be initialized")
	}
}

// ── writeMessage ──────────────────────────────────────────────────────────────

func TestWriteMessage_WritesJSONToOut(t *testing.T) {
	var buf strings.Builder
	b := New(0)
	b.out = &buf
	b.writeMessage(map[string]any{"jsonrpc": "2.0", "method": "test"})
	got := buf.String()
	if !strings.Contains(got, "jsonrpc") {
		t.Errorf("expected JSON in output, got %q", got)
	}
	if !strings.HasSuffix(strings.TrimSpace(got), "}") {
		t.Errorf("expected newline-terminated JSON, got %q", got)
	}
}

func TestWriteMessage_NoMethodFallsBackToID(t *testing.T) {
	// When msg has no "method" key, writeMessage uses msg["id"] instead.
	var buf strings.Builder
	b := New(0)
	b.out = &buf
	b.writeMessage(map[string]any{"jsonrpc": "2.0", "id": "req-fallback"})
	got := buf.String()
	if !strings.Contains(got, "req-fallback") {
		t.Errorf("expected id in output, got %q", got)
	}
}

// errWriter is an io.Writer that always returns an error.
type errWriter struct{}

func (e errWriter) Write(_ []byte) (int, error) {
	return 0, fmt.Errorf("simulated write error")
}

func TestWriteMessage_WriteError_NoPanic(t *testing.T) {
	// When b.out fails, writeMessage must not panic — it just logs the error.
	b := New(0)
	b.out = errWriter{}
	b.writeMessage(map[string]any{"jsonrpc": "2.0", "method": "test"})
	// If we reach here without panic, the error path was handled correctly.
}

// ── handleInitialize ──────────────────────────────────────────────────────────

func TestHandleInitialize_WritesProtocolVersion(t *testing.T) {
	var buf strings.Builder
	b := New(0)
	b.out = &buf
	b.handleInitialize("req-1", map[string]any{})
	got := buf.String()
	if !strings.Contains(got, "protocolVersion") {
		t.Errorf("handleInitialize: expected protocolVersion in output, got %q", got)
	}
	if !strings.Contains(got, "req-1") {
		t.Errorf("handleInitialize: expected request ID in output, got %q", got)
	}
}

// ── handleMessage dispatch ────────────────────────────────────────────────────

func newBuf() (*Bridge, *strings.Builder) {
	var buf strings.Builder
	b := New(0)
	b.out = &buf
	return b, &buf
}

func TestHandleMessage_SessionLoad_NotSupported(t *testing.T) {
	b, buf := newBuf()
	b.handleMessage(map[string]any{
		"method": "session/load",
		"id":     "r1",
		"params": map[string]any{},
	})
	got := buf.String()
	if !strings.Contains(got, "-32601") {
		t.Errorf("session/load: expected -32601, got %q", got)
	}
}

func TestHandleMessage_SessionList_NotSupported(t *testing.T) {
	b, buf := newBuf()
	b.handleMessage(map[string]any{
		"method": "session/list",
		"id":     "r2",
		"params": map[string]any{},
	})
	got := buf.String()
	if !strings.Contains(got, "-32601") {
		t.Errorf("session/list: expected -32601, got %q", got)
	}
}

func TestHandleMessage_SessionClose_ReturnsOk(t *testing.T) {
	b, buf := newBuf()
	b.handleMessage(map[string]any{
		"method": "session/close",
		"id":     "r3",
		"params": map[string]any{},
	})
	got := buf.String()
	if !strings.Contains(got, "r3") {
		t.Errorf("session/close: expected request id in response, got %q", got)
	}
}

func TestHandleMessage_EmptyMethod_WithID_ReturnsError(t *testing.T) {
	b, buf := newBuf()
	b.handleMessage(map[string]any{
		"method": "",
		"id":     "r4",
		"params": map[string]any{},
	})
	got := buf.String()
	if !strings.Contains(got, "invalid request") {
		t.Errorf("empty method: expected 'invalid request', got %q", got)
	}
}

func TestHandleMessage_EmptyMethod_NoID_SilentlyIgnored(t *testing.T) {
	b, buf := newBuf()
	b.handleMessage(map[string]any{
		"method": "",
		"params": map[string]any{},
	})
	// No id → no response written
	got := buf.String()
	if got != "" {
		t.Errorf("empty method with no id: expected no output, got %q", got)
	}
}

func TestHandleMessage_UnknownMethod_WithID_MethodNotFound(t *testing.T) {
	b, buf := newBuf()
	b.handleMessage(map[string]any{
		"method": "unknown/method",
		"id":     "r5",
		"params": map[string]any{},
	})
	got := buf.String()
	if !strings.Contains(got, "method not found") {
		t.Errorf("unknown method: expected 'method not found', got %q", got)
	}
}

func TestHandleMessage_UnknownMethod_NoID_SilentlyIgnored(t *testing.T) {
	b, buf := newBuf()
	b.handleMessage(map[string]any{
		"method": "unknown/method",
		"params": map[string]any{},
	})
	got := buf.String()
	if got != "" {
		t.Errorf("unknown method no id: expected no output, got %q", got)
	}
}

func TestHandleMessage_NilParams_Defaults(t *testing.T) {
	b, buf := newBuf()
	// params not present → should default to empty map, not panic
	b.handleMessage(map[string]any{
		"method": "session/load",
		"id":     "r6",
	})
	got := buf.String()
	if !strings.Contains(got, "-32601") {
		t.Errorf("nil params: expected error response, got %q", got)
	}
}

// ── handleSessionNew – missing cwd ────────────────────────────────────────────

func TestHandleSessionNew_NoCwd_ReturnsError(t *testing.T) {
	b, buf := newBuf()
	b.handleMessage(map[string]any{
		"method": "session/new",
		"id":     "r7",
		"params": map[string]any{
			// no cwd
		},
	})
	got := buf.String()
	if !strings.Contains(got, "cwd") {
		t.Errorf("session/new no-cwd: expected 'cwd' error, got %q", got)
	}
}

// ── handleSessionCancel – unknown session ────────────────────────────────────

func TestHandleSessionCancel_UnknownSession_NoPanic(t *testing.T) {
	b, _ := newBuf()
	// Unknown sessionId → should return silently without panic
	b.handleMessage(map[string]any{
		"method": "session/cancel",
		"params": map[string]any{"sessionId": "nonexistent-session"},
	})
}

// ── handleSessionPrompt – unknown session ────────────────────────────────────

func TestHandleSessionPrompt_UnknownSession_ReturnsError(t *testing.T) {
	b, buf := newBuf()
	b.handleMessage(map[string]any{
		"method": "session/prompt",
		"id":     "r8",
		"params": map[string]any{
			"sessionId": "nonexistent-session",
			"prompt":    []any{map[string]any{"type": "text", "text": "hello"}},
		},
	})
	got := buf.String()
	if !strings.Contains(got, "unknown sessionId") {
		t.Errorf("session/prompt unknown: expected 'unknown sessionId', got %q", got)
	}
}

func TestHandleSessionPrompt_MissingPrompt_ReturnsError(t *testing.T) {
	b, buf := newBuf()
	// Create a session first (with cwd)
	b.sessions["sess1"] = &sessionState{sessionID: "sess1", cwd: "/tmp", ag: &agent.GenericAgent{}}
	b.handleMessage(map[string]any{
		"method": "session/prompt",
		"id":     "r9",
		"params": map[string]any{
			"sessionId": "sess1",
			// no prompt
		},
	})
	got := buf.String()
	if !strings.Contains(got, "-32602") {
		t.Errorf("session/prompt missing: expected -32602, got %q", got)
	}
}

func TestHandleSessionPrompt_EmptyTextPrompt_ReturnsError(t *testing.T) {
	b, buf := newBuf()
	b.sessions["sess2"] = &sessionState{sessionID: "sess2", cwd: "/tmp", ag: &agent.GenericAgent{}}
	b.handleMessage(map[string]any{
		"method": "session/prompt",
		"id":     "r10",
		"params": map[string]any{
			"sessionId": "sess2",
			"prompt":    []any{map[string]any{"type": "text", "text": ""}},
		},
	})
	got := buf.String()
	if !strings.Contains(got, "-32602") {
		t.Errorf("session/prompt empty text: expected -32602, got %q", got)
	}
}

// ── handleSessionNew – success path ──────────────────────────────────────────

func TestHandleSessionNew_AbsoluteCwd_ReturnsSessionId(t *testing.T) {
	b, buf := newBuf()
	tmp := t.TempDir()
	b.handleMessage(map[string]any{
		"method": "session/new",
		"id":     "r20",
		"params": map[string]any{
			"cwd": tmp,
		},
	})
	got := buf.String()
	if !strings.Contains(got, "sessionId") {
		t.Errorf("session/new abs cwd: expected sessionId in response, got %q", got)
	}
}

func TestHandleSessionNew_RelativeCwd_ReturnsSessionId(t *testing.T) {
	b, buf := newBuf()
	b.handleMessage(map[string]any{
		"method": "session/new",
		"id":     "r21",
		"params": map[string]any{
			"cwd": ".", // relative — exercises filepath.Abs branch
		},
	})
	got := buf.String()
	if !strings.Contains(got, "sessionId") {
		t.Errorf("session/new relative cwd: expected sessionId in response, got %q", got)
	}
}

// ── handleSessionCancel – existing session with no active prompt ──────────────

func TestHandleSessionCancel_ExistingSessionNoPrompt_NoPanic(t *testing.T) {
	b, _ := newBuf()
	b.sessions["sess-cancel"] = &sessionState{
		sessionID: "sess-cancel",
		cwd:       t.TempDir(),
		ag:        &agent.GenericAgent{},
	}
	// Should return without panic because currentPromptID == nil
	b.handleMessage(map[string]any{
		"method": "session/cancel",
		"params": map[string]any{"sessionId": "sess-cancel"},
	})
}

// ── handleSessionCancel – active prompt triggers Abort ────────────────────────

func TestHandleSessionCancel_ActivePrompt_NoPanic(t *testing.T) {
	b, _ := newBuf()
	b.sessions["sess-active"] = &sessionState{
		sessionID:       "sess-active",
		cwd:             t.TempDir(),
		ag:              &agent.GenericAgent{},
		currentPromptID: "active-req",
	}
	// ag.Abort() is called; because isRunning=false on zero-value GenericAgent it returns immediately.
	b.handleMessage(map[string]any{
		"method": "session/cancel",
		"params": map[string]any{"sessionId": "sess-active"},
	})
}

// ── handleSessionPrompt – busy session ───────────────────────────────────────

func TestHandleSessionPrompt_BusySession_ReturnsError(t *testing.T) {
	b, buf := newBuf()
	b.sessions["sess-busy"] = &sessionState{
		sessionID:       "sess-busy",
		cwd:             t.TempDir(),
		ag:              &agent.GenericAgent{},
		currentPromptID: "already-active",
	}
	b.handleMessage(map[string]any{
		"method": "session/prompt",
		"id":     "r-busy",
		"params": map[string]any{
			"sessionId": "sess-busy",
			"prompt":    []any{map[string]any{"type": "text", "text": "hello"}},
		},
	})
	got := buf.String()
	if !strings.Contains(got, "-32603") {
		t.Errorf("busy session: expected -32603 error, got %q", got)
	}
	if !strings.Contains(got, "active prompt") {
		t.Errorf("busy session: expected 'active prompt' message, got %q", got)
	}
}

// ── drainAgentQueue ───────────────────────────────────────────────────────────

func TestDrainAgentQueue_StreamingThenDone_WritesUpdates(t *testing.T) {
	var buf strings.Builder
	b := New(0)
	b.out = &buf

	sess := &sessionState{sessionID: "drain-sess", cwd: t.TempDir(), ag: &agent.GenericAgent{}}

	ch := make(chan agent.TaskResult, 3)
	ch <- agent.TaskResult{Next: "chunk1", Done: ""}
	ch <- agent.TaskResult{Next: "chunk2", Done: ""}
	ch <- agent.TaskResult{Next: "", Done: "final result"}
	close(ch)

	b.drainAgentQueue(sess, ch)

	got := buf.String()
	if !strings.Contains(got, "chunk1") {
		t.Errorf("expected chunk1 in output, got %q", got)
	}
	if !strings.Contains(got, "agent_message_chunk") {
		t.Errorf("expected agent_message_chunk in output, got %q", got)
	}
}

func TestDrainAgentQueue_DoneOnly_WritesDone(t *testing.T) {
	var buf strings.Builder
	b := New(0)
	b.out = &buf

	sess := &sessionState{sessionID: "drain-sess-2", cwd: t.TempDir(), ag: &agent.GenericAgent{}}

	ch := make(chan agent.TaskResult, 1)
	ch <- agent.TaskResult{Next: "", Done: "final only"}
	close(ch)

	b.drainAgentQueue(sess, ch)

	got := buf.String()
	if !strings.Contains(got, "final only") {
		t.Errorf("expected 'final only' in output, got %q", got)
	}
}

func TestDrainAgentQueue_EmptyChannel_WritesNothing(t *testing.T) {
	var buf strings.Builder
	b := New(0)
	b.out = &buf

	sess := &sessionState{sessionID: "drain-empty", cwd: t.TempDir(), ag: &agent.GenericAgent{}}

	ch := make(chan agent.TaskResult)
	close(ch)

	b.drainAgentQueue(sess, ch)

	if buf.String() != "" {
		t.Errorf("expected no output for empty channel, got %q", buf.String())
	}
}
