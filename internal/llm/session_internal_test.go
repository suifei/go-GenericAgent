package llm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── messagesToClaude ──────────────────────────────────────────────────────────

func TestMessagesToClaude_SkipsSystemRole(t *testing.T) {
	msgs := []Message{
		{Role: "system", Content: "system instructions"},
		{Role: "user", Content: "hello"},
	}
	got := messagesToClaude(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1 message (system skipped), got %d", len(got))
	}
	if got[0]["role"] != "user" {
		t.Errorf("expected user role, got %q", got[0]["role"])
	}
}

func TestMessagesToClaude_TextBlock(t *testing.T) {
	msgs := []Message{{Role: "user", Content: "hello world"}}
	got := messagesToClaude(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1 message, got %d", len(got))
	}
	blocks, _ := got[0]["content"].([]map[string]any)
	if len(blocks) == 0 {
		t.Fatal("expected at least 1 content block")
	}
	if blocks[0]["type"] != "text" {
		t.Errorf("expected text type, got %q", blocks[0]["type"])
	}
	if blocks[0]["text"] != "hello world" {
		t.Errorf("expected text 'hello world', got %q", blocks[0]["text"])
	}
}

func TestMessagesToClaude_EmptyContent_FallbackBlock(t *testing.T) {
	msgs := []Message{{Role: "user", Content: ""}}
	got := messagesToClaude(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1 message, got %d", len(got))
	}
	blocks, _ := got[0]["content"].([]map[string]any)
	// Empty string → ContentToBlocks returns nil → fallback {"type":"text","text":""}
	if len(blocks) == 0 {
		t.Error("expected fallback block for empty content")
	}
}

func TestMessagesToClaude_ThinkingBlock(t *testing.T) {
	thinking := ContentBlock{Type: "thinking", Thinking: "my inner thought", Signature: "sig123"}
	msgs := []Message{{Role: "assistant", Content: []ContentBlock{thinking}}}
	got := messagesToClaude(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1 message, got %d", len(got))
	}
	blocks, _ := got[0]["content"].([]map[string]any)
	if len(blocks) == 0 {
		t.Fatal("expected blocks")
	}
	b := blocks[0]
	if b["type"] != "thinking" {
		t.Errorf("type: got %q, want thinking", b["type"])
	}
	if b["thinking"] != "my inner thought" {
		t.Errorf("thinking: got %q", b["thinking"])
	}
	if b["signature"] != "sig123" {
		t.Errorf("signature: got %q", b["signature"])
	}
}

func TestMessagesToClaude_ToolUseBlock(t *testing.T) {
	tu := ContentBlock{
		Type:  "tool_use",
		ID:    "call_abc",
		Name:  "bash",
		Input: map[string]any{"code": "ls"},
	}
	msgs := []Message{{Role: "assistant", Content: []ContentBlock{tu}}}
	got := messagesToClaude(msgs)
	blocks, _ := got[0]["content"].([]map[string]any)
	if len(blocks) == 0 {
		t.Fatal("expected tool_use block")
	}
	b := blocks[0]
	if b["type"] != "tool_use" {
		t.Errorf("type: got %q, want tool_use", b["type"])
	}
	if b["id"] != "call_abc" {
		t.Errorf("id: got %q", b["id"])
	}
	if b["name"] != "bash" {
		t.Errorf("name: got %q", b["name"])
	}
}

func TestMessagesToClaude_ToolResultBlock(t *testing.T) {
	tr := ContentBlock{
		Type:      "tool_result",
		ToolUseID: "call_abc",
		Content:   "ls output",
	}
	msgs := []Message{{Role: "user", Content: []ContentBlock{tr}}}
	got := messagesToClaude(msgs)
	blocks, _ := got[0]["content"].([]map[string]any)
	if len(blocks) == 0 {
		t.Fatal("expected tool_result block")
	}
	b := blocks[0]
	if b["type"] != "tool_result" {
		t.Errorf("type: got %q, want tool_result", b["type"])
	}
	if b["tool_use_id"] != "call_abc" {
		t.Errorf("tool_use_id: got %q", b["tool_use_id"])
	}
}

func TestMessagesToClaude_CacheControl_Preserved(t *testing.T) {
	cc := map[string]string{"type": "ephemeral"}
	block := ContentBlock{Type: "text", Text: "cached text", CacheControl: cc}
	msgs := []Message{{Role: "user", Content: []ContentBlock{block}}}
	got := messagesToClaude(msgs)
	blocks, _ := got[0]["content"].([]map[string]any)
	if len(blocks) == 0 {
		t.Fatal("expected blocks")
	}
	if blocks[0]["cache_control"] == nil {
		t.Error("expected cache_control to be preserved")
	}
}

// ── messagesToOAI ─────────────────────────────────────────────────────────────

func TestMessagesToOAI_SkipsSystemRole(t *testing.T) {
	msgs := []Message{
		{Role: "system", Content: "system instructions"},
		{Role: "user", Content: "hello"},
	}
	got := messagesToOAI(msgs)
	for _, m := range got {
		if m["role"] == "system" {
			t.Error("system message should be skipped")
		}
	}
}

func TestMessagesToOAI_UserTextBlock(t *testing.T) {
	msgs := []Message{{Role: "user", Content: "hi there"}}
	got := messagesToOAI(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1 message, got %d", len(got))
	}
	if got[0]["role"] != "user" {
		t.Errorf("role: got %q, want user", got[0]["role"])
	}
	content, _ := got[0]["content"].([]map[string]any)
	if len(content) == 0 {
		t.Fatal("expected content blocks")
	}
	if content[0]["text"] != "hi there" {
		t.Errorf("text: got %q", content[0]["text"])
	}
}

func TestMessagesToOAI_AssistantWithTextAndToolCall(t *testing.T) {
	blocks := []ContentBlock{
		{Type: "text", Text: "I will call bash"},
		{Type: "tool_use", ID: "call_1", Name: "bash", Input: map[string]any{"code": "echo hi"}},
	}
	msgs := []Message{{Role: "assistant", Content: blocks}}
	got := messagesToOAI(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1 message, got %d", len(got))
	}
	m := got[0]
	if m["role"] != "assistant" {
		t.Errorf("role: got %q", m["role"])
	}
	toolCalls, _ := m["tool_calls"].([]map[string]any)
	if len(toolCalls) == 0 {
		t.Error("expected tool_calls")
	}
	if toolCalls[0]["id"] != "call_1" {
		t.Errorf("tool_call id: got %q", toolCalls[0]["id"])
	}
}

func TestMessagesToOAI_AssistantWithThinking(t *testing.T) {
	blocks := []ContentBlock{
		{Type: "thinking", Thinking: "let me reason"},
		{Type: "text", Text: "my answer"},
	}
	msgs := []Message{{Role: "assistant", Content: blocks}}
	got := messagesToOAI(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1 message, got %d", len(got))
	}
	if got[0]["reasoning_content"] != "let me reason" {
		t.Errorf("reasoning_content: got %q", got[0]["reasoning_content"])
	}
}

func TestMessagesToOAI_AssistantNoText_NoTools_ContentIsDot(t *testing.T) {
	blocks := []ContentBlock{{Type: "thinking", Thinking: "only thinking, no text"}}
	msgs := []Message{{Role: "assistant", Content: blocks}}
	got := messagesToOAI(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1, got %d", len(got))
	}
	// No text blocks, no tool calls → content should be "." (default)
	if got[0]["content"] != "." {
		t.Errorf("expected '.', got %v", got[0]["content"])
	}
}

func TestMessagesToOAI_UserWithToolResult(t *testing.T) {
	blocks := []ContentBlock{
		{Type: "text", Text: "preceding text"},
		{Type: "tool_result", ToolUseID: "call_1", Content: "tool output"},
	}
	msgs := []Message{{Role: "user", Content: blocks}}
	got := messagesToOAI(msgs)
	// text parts should be flushed before the tool_result
	var hasUser, hasTool bool
	for _, m := range got {
		if m["role"] == "user" {
			hasUser = true
		}
		if m["role"] == "tool" {
			hasTool = true
			if m["tool_call_id"] != "call_1" {
				t.Errorf("tool_call_id: got %q", m["tool_call_id"])
			}
		}
	}
	if !hasUser {
		t.Error("expected user message with text parts")
	}
	if !hasTool {
		t.Error("expected tool message for tool_result")
	}
}

// ── loadMykeys error paths ────────────────────────────────────────────────────

func TestLoadMykeys_BadJSONFile_ReturnsError(t *testing.T) {
	// Write a mykey.json with invalid JSON to the cwd
	tmp := t.TempDir()
	mykeyFile := filepath.Join(tmp, "mykey.json")
	os.WriteFile(mykeyFile, []byte("not valid json {{{"), 0o644)

	orig, _ := os.Getwd()
	t.Chdir(tmp)
	defer os.Chdir(orig)

	// Reset cache so loadMykeys will re-read
	mykeyMu.Lock()
	mykeyPath = ""
	mykeysCache = nil
	mykeyMu.Unlock()

	_, err := loadMykeys()
	if err == nil {
		t.Error("expected error for invalid JSON mykey.json")
	}
	if !strings.Contains(err.Error(), "parsing") {
		t.Errorf("expected 'parsing' in error, got %q", err.Error())
	}

	// Restore global state
	mykeyMu.Lock()
	mykeyPath = ""
	mykeysCache = nil
	mykeyMu.Unlock()
}

func TestLoadMykeys_NoFileFound_ReturnsError(t *testing.T) {
	tmp := t.TempDir()

	orig, _ := os.Getwd()
	t.Chdir(tmp)
	defer os.Chdir(orig)

	mykeyMu.Lock()
	mykeyPath = ""
	mykeysCache = nil
	mykeyMu.Unlock()

	_, err := loadMykeys()
	if err == nil {
		t.Error("expected error when no mykey.json found")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' in error, got %q", err.Error())
	}

	mykeyMu.Lock()
	mykeyPath = ""
	mykeysCache = nil
	mykeyMu.Unlock()
}

// ── writeLLMLog ───────────────────────────────────────────────────────────────

func TestWriteLLMLog_WithExplicitPath_WritesToFile(t *testing.T) {
	tmp := t.TempDir()
	logPath := filepath.Join(tmp, "test_log.txt")

	writeLLMLog("PROMPT", "test content here", logPath)

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("expected log file to exist: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "PROMPT") {
		t.Errorf("expected PROMPT label in log, got %q", content)
	}
	if !strings.Contains(content, "test content here") {
		t.Errorf("expected content in log, got %q", content)
	}
}

func TestWriteLLMLog_EmptyPath_UsesDefaultDir(t *testing.T) {
	// Empty path → uses ScriptDir()/temp/model_responses/
	// Should not panic or crash even if dir creation fails in some envs
	writeLLMLog("RESPONSE", "some response", "")
	// Verify it doesn't panic; success if no panic
}

// ── ResolveSession / ResolveClient ────────────────────────────────────────────

// resolveSessionSetup writes a fake mykey.json and resets the global cache.
// It registers a Cleanup to restore globals when the test exits.
func resolveSessionSetup(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	const fakeMykey = `{
		"test_oai":          {"api_key":"sk-test","api_base":"http://localhost/v1","model":"gpt-4"},
		"test_native_oai":   {"api_key":"sk-test","api_base":"http://localhost/v1","model":"gpt-4"},
		"test_native_claude":{"api_key":"sk-ant-test","api_base":"http://localhost/v1","model":"claude-3"},
		"test_claude":       {"api_key":"sk-ant-test","api_base":"http://localhost/v1","model":"claude-3"},
		"test_unknown":      {"api_key":"sk-test"},
		"test_not_map":      "just a string"
	}`
	if err := os.WriteFile(filepath.Join(tmp, "mykey.json"), []byte(fakeMykey), 0o644); err != nil {
		t.Fatal(err)
	}
	// t.Chdir registers a t.Cleanup to restore CWD when the test ends.
	t.Chdir(tmp)

	mykeyMu.Lock()
	mykeyPath = ""
	mykeysCache = nil
	mykeyMu.Unlock()

	t.Cleanup(func() {
		mykeyMu.Lock()
		mykeyPath = ""
		mykeysCache = nil
		mykeyMu.Unlock()
	})
}

func TestResolveSession_KeyNotFound_ReturnsError(t *testing.T) {
	resolveSessionSetup(t)
	_, err := ResolveSession("nonexistent_config_xyz")
	if err == nil {
		t.Error("expected error for nonexistent config key, got nil")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' in error, got %q", err.Error())
	}
}

func TestResolveSession_NotAMap_ReturnsError(t *testing.T) {
	resolveSessionSetup(t)
	_, err := ResolveSession("test_not_map")
	if err == nil {
		t.Error("expected error when config value is not a map, got nil")
	}
	if !strings.Contains(err.Error(), "not a map") {
		t.Errorf("expected 'not a map' in error, got %q", err.Error())
	}
}

func TestResolveSession_UnknownType_ReturnsError(t *testing.T) {
	resolveSessionSetup(t)
	_, err := ResolveSession("test_unknown")
	if err == nil {
		t.Error("expected error for unknown session type, got nil")
	}
	if !strings.Contains(err.Error(), "unknown session type") {
		t.Errorf("expected 'unknown session type' in error, got %q", err.Error())
	}
}

func TestResolveSession_OAIKey_ReturnsOAISession(t *testing.T) {
	resolveSessionSetup(t)
	s, err := ResolveSession("test_oai")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s == nil {
		t.Fatal("expected non-nil session")
	}
	if s.IsNative() {
		t.Error("test_oai should return a non-native OAI session")
	}
}

func TestResolveSession_NativeOAIKey_ReturnsNativeSession(t *testing.T) {
	resolveSessionSetup(t)
	s, err := ResolveSession("test_native_oai")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !s.IsNative() {
		t.Error("test_native_oai should return a native session")
	}
}

func TestResolveSession_ClaudeKey_ReturnsClaudeSession(t *testing.T) {
	resolveSessionSetup(t)
	s, err := ResolveSession("test_claude")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s == nil {
		t.Fatal("expected non-nil session")
	}
	if s.IsNative() {
		t.Error("test_claude should return a non-native Claude session")
	}
}

func TestResolveSession_NativeClaudeKey_ReturnsNativeSession(t *testing.T) {
	resolveSessionSetup(t)
	s, err := ResolveSession("test_native_claude")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !s.IsNative() {
		t.Error("test_native_claude should return a native session")
	}
}

func TestResolveClient_OAIKey_ReturnsToolClient(t *testing.T) {
	resolveSessionSetup(t)
	c, err := ResolveClient("test_oai")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c == nil {
		t.Fatal("expected non-nil client")
	}
}

func TestResolveClient_NativeOAIKey_ReturnsNativeToolClient(t *testing.T) {
	resolveSessionSetup(t)
	c, err := ResolveClient("test_native_oai")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c == nil {
		t.Fatal("expected non-nil native tool client")
	}
}

func TestResolveClient_Error_Propagates(t *testing.T) {
	resolveSessionSetup(t)
	_, err := ResolveClient("nonexistent_config_xyz")
	if err == nil {
		t.Error("expected error to propagate from ResolveSession")
	}
}

func TestResolveSession_ReloadMykeysFails_ReturnsError(t *testing.T) {
	// Empty temp dir → no mykey.json → ReloadMykeys returns error → ResolveSession returns it.
	tmp := t.TempDir()
	t.Chdir(tmp)

	mykeyMu.Lock()
	mykeyPath = ""
	mykeysCache = nil
	mykeyMu.Unlock()

	t.Cleanup(func() {
		mykeyMu.Lock()
		mykeyPath = ""
		mykeysCache = nil
		mykeyMu.Unlock()
	})

	_, err := ResolveSession("any_config")
	if err == nil {
		t.Error("expected error when mykey.json not found, got nil")
	}
}
