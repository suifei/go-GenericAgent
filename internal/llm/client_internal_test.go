package llm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ── firstMap ──────────────────────────────────────────────────────────────────

func TestFirstMap_FirstNonNil(t *testing.T) {
	a := map[string]any{"k": "a"}
	b := map[string]any{"k": "b"}
	got := firstMap(a, b)
	if got["k"] != "a" {
		t.Errorf("got %v, want a (first non-nil)", got)
	}
}

func TestFirstMap_SkipsNil(t *testing.T) {
	b := map[string]any{"k": "b"}
	got := firstMap(nil, b)
	if got["k"] != "b" {
		t.Errorf("got %v, want b (skipped nil)", got)
	}
}

func TestFirstMap_AllNil(t *testing.T) {
	got := firstMap(nil, nil)
	if got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestFirstMap_NonMapSkipped(t *testing.T) {
	b := map[string]any{"k": "v"}
	got := firstMap("string", 42, b)
	if got["k"] != "v" {
		t.Errorf("non-map values should be skipped, got %v", got)
	}
}

func TestFirstMap_NoArgs(t *testing.T) {
	got := firstMap()
	if got != nil {
		t.Errorf("expected nil for no args, got %v", got)
	}
}

// ── deepCopyTools ─────────────────────────────────────────────────────────────

func TestDeepCopyTools_Nil(t *testing.T) {
	got := deepCopyTools(nil)
	if got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestDeepCopyTools_Empty(t *testing.T) {
	got := deepCopyTools([]Tool{})
	if len(got) != 0 {
		t.Errorf("expected empty slice, got %v", got)
	}
}

func TestDeepCopyTools_CopiesName(t *testing.T) {
	tools := []Tool{{"name": "bash"}}
	got := deepCopyTools(tools)
	if len(got) != 1 || got[0]["name"] != "bash" {
		t.Errorf("expected bash tool, got %v", got)
	}
}

func TestDeepCopyTools_IsDeepCopy(t *testing.T) {
	tools := []Tool{{"name": "original"}}
	got := deepCopyTools(tools)
	// Mutate original — copy should not be affected
	tools[0]["name"] = "mutated"
	if got[0]["name"] != "original" {
		t.Errorf("deep copy affected by mutation: got %q", got[0]["name"])
	}
}

func TestDeepCopyTools_MultipleTools(t *testing.T) {
	tools := []Tool{{"name": "bash"}, {"name": "python"}, {"name": "write_file"}}
	got := deepCopyTools(tools)
	if len(got) != 3 {
		t.Errorf("expected 3 tools, got %d", len(got))
	}
	if got[2]["name"] != "write_file" {
		t.Errorf("third tool: got %q, want write_file", got[2]["name"])
	}
}

// ── thinkingPrompt ────────────────────────────────────────────────────────────

func TestThinkingPrompt_DefaultZH(t *testing.T) {
	os.Unsetenv("GA_LANG")
	got := thinkingPrompt()
	if got == "" {
		t.Error("thinkingPrompt returned empty")
	}
}

func TestThinkingPrompt_EnglishWhenEnvSet(t *testing.T) {
	os.Setenv("GA_LANG", "en")
	defer os.Unsetenv("GA_LANG")
	got := thinkingPrompt()
	if !strings.Contains(got, "Action Protocol") {
		t.Errorf("expected English prompt, got %q", got)
	}
}

// ── parseMixedResponse ────────────────────────────────────────────────────────

func TestParseMixedResponse_PlainText(t *testing.T) {
	c := &ToolClient{}
	resp := c.parseMixedResponse("just some text")
	if resp.Content != "just some text" {
		t.Errorf("content: got %q", resp.Content)
	}
	if len(resp.ToolCalls) != 0 {
		t.Errorf("expected no tool calls, got %d", len(resp.ToolCalls))
	}
}

func TestParseMixedResponse_ExtractsThinking(t *testing.T) {
	c := &ToolClient{}
	resp := c.parseMixedResponse("<thinking>internal thought</thinking>\noutput text")
	if resp.Thinking != "internal thought" {
		t.Errorf("thinking: got %q", resp.Thinking)
	}
	if !strings.Contains(resp.Content, "output text") {
		t.Errorf("content: got %q", resp.Content)
	}
}

func TestParseMixedResponse_ExtractsToolCall(t *testing.T) {
	c := &ToolClient{}
	text := "before\n<tool_call>\n{\"name\":\"bash\",\"arguments\":{\"code\":\"ls\"}}\n</tool_call>\nafter"
	resp := c.parseMixedResponse(text)
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(resp.ToolCalls))
	}
	if resp.ToolCalls[0].Function.Name != "bash" {
		t.Errorf("tool name: got %q", resp.ToolCalls[0].Function.Name)
	}
}

func TestParseMixedResponse_RawPreserved(t *testing.T) {
	c := &ToolClient{}
	original := "original text content"
	resp := c.parseMixedResponse(original)
	if resp.Raw != original {
		t.Errorf("raw: got %q, want %q", resp.Raw, original)
	}
}

// ── prepareToolInstruction ────────────────────────────────────────────────────

func TestPrepareToolInstruction_NoTools_Empty(t *testing.T) {
	c := &ToolClient{}
	got := c.prepareToolInstruction(nil)
	if got != "" {
		t.Errorf("expected empty for no tools, got %q", got)
	}
}

func TestPrepareToolInstruction_WithTools_ContainsToolName(t *testing.T) {
	os.Unsetenv("GA_LANG")
	c := &ToolClient{}
	tools := []Tool{{"name": "bash", "description": "run bash"}}
	got := c.prepareToolInstruction(tools)
	if !strings.Contains(got, "bash") {
		t.Errorf("expected tool name in instruction, got %q", got)
	}
}

func TestPrepareToolInstruction_SecondCall_SameTools_ShortResponse(t *testing.T) {
	os.Unsetenv("GA_LANG")
	c := &ToolClient{}
	tools := []Tool{{"name": "bash"}}
	c.prepareToolInstruction(tools)        // first call sets lastTools
	got := c.prepareToolInstruction(tools) // second call — same tools
	if !strings.Contains(got, "工具库状态") && !strings.Contains(got, "still active") {
		t.Errorf("expected short 'still active' response, got %q", got)
	}
}

func TestPrepareToolInstruction_EN_Lang(t *testing.T) {
	os.Setenv("GA_LANG", "en")
	defer os.Unsetenv("GA_LANG")
	c := &ToolClient{}
	tools := []Tool{{"name": "bash"}}
	got := c.prepareToolInstruction(tools)
	if !strings.Contains(got, "Interaction Protocol") {
		t.Errorf("expected English protocol header, got %q", got)
	}
}

// ── buildProtocolPrompt ───────────────────────────────────────────────────────

func TestBuildProtocolPrompt_SystemContent(t *testing.T) {
	os.Unsetenv("GA_LANG")
	c := &ToolClient{}
	msgs := []map[string]any{
		{"role": "system", "content": "you are helpful"},
		{"role": "user", "content": "hello"},
	}
	got := c.buildProtocolPrompt(msgs, nil)
	if !strings.Contains(got, "you are helpful") {
		t.Errorf("expected system content, got %q", got)
	}
}

func TestBuildProtocolPrompt_EndsWithAssistantMarker(t *testing.T) {
	c := &ToolClient{}
	msgs := []map[string]any{{"role": "user", "content": "hi"}}
	got := c.buildProtocolPrompt(msgs, nil)
	if !strings.HasSuffix(strings.TrimRight(got, " "), "=== ASSISTANT ===\n") {
		t.Errorf("expected ASSISTANT marker at end, got %q", got)
	}
}

func TestBuildProtocolPrompt_UserAndAssistantRoles(t *testing.T) {
	c := &ToolClient{}
	msgs := []map[string]any{
		{"role": "user", "content": "question"},
		{"role": "assistant", "content": "answer"},
		{"role": "user", "content": "follow-up"},
	}
	got := c.buildProtocolPrompt(msgs, nil)
	if !strings.Contains(got, "=== USER ===") {
		t.Errorf("expected USER marker, got %q", got)
	}
	if !strings.Contains(got, "=== ASSISTANT ===") {
		t.Errorf("expected ASSISTANT marker, got %q", got)
	}
}

// ── mapToContentBlock ─────────────────────────────────────────────────────────

func TestMapToContentBlock_TextType(t *testing.T) {
	m := map[string]any{"type": "text", "text": "hello world"}
	b := mapToContentBlock(m)
	if b.Type != "text" || b.Text != "hello world" {
		t.Errorf("text block: got type=%q text=%q", b.Type, b.Text)
	}
}

func TestMapToContentBlock_ThinkingType(t *testing.T) {
	m := map[string]any{"type": "thinking", "thinking": "let me think", "signature": "sig123"}
	b := mapToContentBlock(m)
	if b.Type != "thinking" || b.Thinking != "let me think" || b.Signature != "sig123" {
		t.Errorf("thinking block: got %+v", b)
	}
}

func TestMapToContentBlock_ToolUseType(t *testing.T) {
	m := map[string]any{
		"type":  "tool_use",
		"id":    "call_1",
		"name":  "bash",
		"input": map[string]any{"cmd": "ls"},
	}
	b := mapToContentBlock(m)
	if b.Type != "tool_use" || b.ID != "call_1" || b.Name != "bash" {
		t.Errorf("tool_use block: got %+v", b)
	}
	if b.Input["cmd"] != "ls" {
		t.Errorf("tool_use input: got %v", b.Input)
	}
}

func TestMapToContentBlock_ToolResultType(t *testing.T) {
	m := map[string]any{"type": "tool_result", "tool_use_id": "call_1", "content": "result text"}
	b := mapToContentBlock(m)
	if b.Type != "tool_result" || b.ToolUseID != "call_1" || b.Content != "result text" {
		t.Errorf("tool_result block: got %+v", b)
	}
}

func TestMapToContentBlock_UnknownType(t *testing.T) {
	m := map[string]any{"type": "image", "data": "base64"}
	b := mapToContentBlock(m)
	if b.Type != "image" {
		t.Errorf("unknown type: got %q", b.Type)
	}
	// other fields should be zero
	if b.Text != "" || b.Thinking != "" {
		t.Errorf("unexpected fields set for unknown type: %+v", b)
	}
}

// ── parseMixedResponse — fallback paths ───────────────────────────────────────

func TestParseMixedResponse_WeakXML_DirectJSON(t *testing.T) {
	c := &ToolClient{}
	// <tool_use> with direct JSON (no closing tag) — weak XML fallback
	text := `thinking text
<tool_use>{"name":"bash","arguments":{"cmd":"ls"}}`
	resp := c.parseMixedResponse(text)
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(resp.ToolCalls))
	}
	if resp.ToolCalls[0].Function.Name != "bash" {
		t.Errorf("tool name: got %q", resp.ToolCalls[0].Function.Name)
	}
}

func TestParseMixedResponse_WeakXML_FunctionKey(t *testing.T) {
	c := &ToolClient{}
	// "function" key instead of "name"
	text := `pre<tool_use>{"function":"python","arguments":{"code":"x=1"}}`
	resp := c.parseMixedResponse(text)
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(resp.ToolCalls))
	}
	if resp.ToolCalls[0].Function.Name != "python" {
		t.Errorf("tool name: got %q", resp.ToolCalls[0].Function.Name)
	}
}

func TestParseMixedResponse_WeakXML_ToolKey(t *testing.T) {
	c := &ToolClient{}
	// "tool" key as fallback name
	text := `pre<tool_use>{"tool":"read_file","arguments":{"path":"/tmp"}}`
	resp := c.parseMixedResponse(text)
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(resp.ToolCalls))
	}
	if resp.ToolCalls[0].Function.Name != "read_file" {
		t.Errorf("tool name: got %q", resp.ToolCalls[0].Function.Name)
	}
}

func TestParseMixedResponse_BareJSONFallback(t *testing.T) {
	c := &ToolClient{}
	// Bare JSON with "name" and "arguments" keys — bare JSON fallback
	text := `Here is the response: {"name":"write_file","arguments":{"path":"/out","content":"hello"}}`
	resp := c.parseMixedResponse(text)
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(resp.ToolCalls))
	}
	if resp.ToolCalls[0].Function.Name != "write_file" {
		t.Errorf("tool name: got %q", resp.ToolCalls[0].Function.Name)
	}
}

func TestParseMixedResponse_ThinkAltTag(t *testing.T) {
	c := &ToolClient{}
	// <think>...</think> alternate tag
	resp := c.parseMixedResponse("<think>reasoning here</think>\nfinal answer")
	if resp.Thinking != "reasoning here" {
		t.Errorf("thinking: got %q", resp.Thinking)
	}
	if !strings.Contains(resp.Content, "final answer") {
		t.Errorf("content: got %q", resp.Content)
	}
}

func TestParseMixedResponse_WeakXML_NoName_NoToolCall(t *testing.T) {
	c := &ToolClient{}
	// <tool_use> with JSON that has no name/function/tool key → no tool call extracted
	text := `before<tool_use>{"unknown_key":"value","arguments":{"x":1}}`
	resp := c.parseMixedResponse(text)
	if len(resp.ToolCalls) != 0 {
		t.Errorf("expected 0 tool calls, got %d", len(resp.ToolCalls))
	}
}

// ── buildProtocolPrompt — additional branches ─────────────────────────────────

func TestBuildProtocolPrompt_WithToolResults(t *testing.T) {
	c := &ToolClient{}
	msgs := []map[string]any{
		{
			"role":    "assistant",
			"content": "calling tool",
			"tool_results": []any{
				map[string]any{"content": "tool output here"},
			},
		},
	}
	got := c.buildProtocolPrompt(msgs, nil)
	if !strings.Contains(got, "<tool_result>tool output here</tool_result>") {
		t.Errorf("expected tool_result in output, got %q", got)
	}
}

func TestBuildProtocolPrompt_LargeTokens_ResetsLastTools(t *testing.T) {
	os.Unsetenv("GA_LANG")
	c := &ToolClient{}
	tools := []Tool{{"name": "bash"}}
	// Prime lastTools
	c.prepareToolInstruction(tools)
	// Build with very large content (> 27000 chars → > 9000 tokens)
	longContent := strings.Repeat("x", 27100)
	msgs := []map[string]any{
		{"role": "user", "content": longContent},
	}
	c.buildProtocolPrompt(msgs, tools)
	// Prepare again with same tools → should get FULL instruction (lastTools was reset)
	instruction := c.prepareToolInstruction(tools)
	if strings.Contains(instruction, "still active") || strings.Contains(instruction, "工具库状态") {
		t.Errorf("expected full instruction after token reset, got short: %q", instruction[:min(len(instruction), 80)])
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ── writeLLMLog ───────────────────────────────────────────────────────────────

func TestWriteLLMLog_ExplicitPath(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "sub", "test.log")
	writeLLMLog("MY_LABEL", "log content here", logPath)
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	s := string(data)
	if !strings.Contains(s, "MY_LABEL") {
		t.Errorf("log missing label: %s", s)
	}
	if !strings.Contains(s, "log content here") {
		t.Errorf("log missing content: %s", s)
	}
}

func TestWriteLLMLog_DefaultPath_NoPanic(t *testing.T) {
	// Empty logPath uses ScriptDir/temp/model_responses/ — just ensure no panic
	writeLLMLog("LABEL", "content", "")
}

// ── BaseSession.SetTools ──────────────────────────────────────────────────────

func TestBaseSession_SetTools(t *testing.T) {
	s := NewBaseSession(map[string]any{})
	tools := []Tool{{"name": "bash"}, {"name": "read_file"}}
	s.SetTools(tools)
	if len(s.ToolsField) != 2 {
		t.Fatalf("ToolsField len = %d, want 2", len(s.ToolsField))
	}
	if s.ToolsField[0]["name"] != "bash" {
		t.Errorf("first tool = %v", s.ToolsField[0])
	}
}

func TestBaseSession_GetSetRawAsk(t *testing.T) {
	s := NewBaseSession(map[string]any{})
	if s.getRawAsk() != nil {
		t.Error("getRawAsk should be nil initially")
	}
	s.setRawAsk(nil)
	if s.getRawAsk() != nil {
		t.Error("setRawAsk(nil) should keep nil")
	}
}

// ── ScriptDir ─────────────────────────────────────────────────────────────────

func TestScriptDir_NonEmpty(t *testing.T) {
	dir := ScriptDir()
	if dir == "" {
		t.Error("ScriptDir should return non-empty string")
	}
}

// ── loadMykeys ────────────────────────────────────────────────────────────────

func TestLoadMykeys_ValidJSON(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"apikey":"sk-test","model":"claude-test","name":"test-session"}`)
	if err := os.WriteFile(filepath.Join(dir, "mykey.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(origDir) })

	m, err := loadMykeys()
	if err != nil {
		t.Fatalf("loadMykeys: %v", err)
	}
	if m["apikey"] != "sk-test" {
		t.Errorf("apikey = %v", m["apikey"])
	}
	if m["model"] != "claude-test" {
		t.Errorf("model = %v", m["model"])
	}
}

func TestLoadMykeys_NotFound_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(origDir) })

	_, err = loadMykeys()
	if err == nil {
		t.Error("expected error when mykey.json not found")
	}
}

// ── ReloadMykeys ──────────────────────────────────────────────────────────────

func TestReloadMykeys_LoadAndCache(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"apikey":"reload-key","model":"m1","name":"n1"}`)
	if err := os.WriteFile(filepath.Join(dir, "mykey.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	// Reset and restore global state
	mykeyMu.Lock()
	savedPath, savedMtime, savedCache := mykeyPath, mykeyMtime, mykeysCache
	mykeyPath, mykeyMtime, mykeysCache = "", 0, nil
	mykeyMu.Unlock()
	t.Cleanup(func() {
		mykeyMu.Lock()
		mykeyPath, mykeyMtime, mykeysCache = savedPath, savedMtime, savedCache
		mykeyMu.Unlock()
		os.Chdir(origDir)
	})

	// First load → changed=true
	mk, changed, err := ReloadMykeys()
	if err != nil {
		t.Fatalf("first ReloadMykeys: %v", err)
	}
	if !changed {
		t.Error("expected changed=true on first load")
	}
	if mk["apikey"] != "reload-key" {
		t.Errorf("apikey = %v", mk["apikey"])
	}

	// Second call, same mtime → changed=false
	mk2, changed2, err2 := ReloadMykeys()
	if err2 != nil {
		t.Fatalf("second ReloadMykeys: %v", err2)
	}
	if changed2 {
		t.Error("expected changed=false on second call with same mtime")
	}
	if mk2["apikey"] != "reload-key" {
		t.Errorf("apikey second = %v", mk2["apikey"])
	}
}

func TestReloadMykeys_NoFile_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	mykeyMu.Lock()
	savedPath, savedMtime, savedCache := mykeyPath, mykeyMtime, mykeysCache
	mykeyPath, mykeyMtime, mykeysCache = "", 0, nil
	mykeyMu.Unlock()
	t.Cleanup(func() {
		mykeyMu.Lock()
		mykeyPath, mykeyMtime, mykeysCache = savedPath, savedMtime, savedCache
		mykeyMu.Unlock()
		os.Chdir(origDir)
	})

	_, _, err = ReloadMykeys()
	if err == nil {
		t.Error("expected error when mykey.json not found")
	}
}

// ── splitConcatJSON ───────────────────────────────────────────────────────────

func TestSplitConcatJSON_SingleObject(t *testing.T) {
	parts := splitConcatJSON(`{"a":1}`)
	if len(parts) != 1 || parts[0] != `{"a":1}` {
		t.Errorf("single: got %v", parts)
	}
}

func TestSplitConcatJSON_TwoParts(t *testing.T) {
	parts := splitConcatJSON(`{"a":1}{"b":2}`)
	if len(parts) != 2 {
		t.Fatalf("expected 2 parts, got %d: %v", len(parts), parts)
	}
	if parts[0] != `{"a":1}` || parts[1] != `{"b":2}` {
		t.Errorf("parts: %v", parts)
	}
}

func TestSplitConcatJSON_Nested(t *testing.T) {
	parts := splitConcatJSON(`{"a":{"x":1}}{"b":2}`)
	if len(parts) != 2 {
		t.Fatalf("nested: expected 2 parts, got %d", len(parts))
	}
}

func TestSplitConcatJSON_Empty(t *testing.T) {
	parts := splitConcatJSON("")
	if len(parts) != 0 {
		t.Errorf("empty: got %v", parts)
	}
}

// ── tryParseToolArgs ──────────────────────────────────────────────────────────

func TestTryParseToolArgs_Empty(t *testing.T) {
	result := tryParseToolArgs("")
	if len(result) != 1 {
		t.Fatalf("empty: expected 1 result, got %d", len(result))
	}
}

func TestTryParseToolArgs_ValidJSON(t *testing.T) {
	result := tryParseToolArgs(`{"key":"val"}`)
	if len(result) != 1 || result[0]["key"] != "val" {
		t.Errorf("valid: got %v", result)
	}
}

func TestTryParseToolArgs_ConcatJSON(t *testing.T) {
	result := tryParseToolArgs(`{"a":1}{"b":2}`)
	if len(result) != 2 {
		t.Fatalf("concat: expected 2 results, got %d", len(result))
	}
}

func TestTryParseToolArgs_InvalidJSON_RawFallback(t *testing.T) {
	result := tryParseToolArgs("not-json")
	if len(result) != 1 {
		t.Fatalf("invalid: expected 1 result, got %d", len(result))
	}
	if _, ok := result[0]["_raw"]; !ok {
		t.Errorf("invalid: expected _raw key, got %v", result[0])
	}
}

// ── CompressHistoryTags ───────────────────────────────────────────────────────

func TestCompressHistoryTags_Force_CompressesHistoryTag(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "<history>lots of old content</history>current"},
	}
	// force=true resets counter → executes compression regardless of modulo
	CompressHistoryTags(msgs, 0, 50, true)
	if s, ok := msgs[0].Content.(string); ok {
		if strings.Contains(s, "lots of old content") {
			t.Error("expected history tag content to be collapsed")
		}
	}
}

func TestCompressHistoryTags_Force_CompressesThinkingBlock(t *testing.T) {
	longThink := strings.Repeat("x", 200)
	msgs := []Message{
		{Role: "assistant", Content: "<thinking>" + longThink + "</thinking>done"},
	}
	CompressHistoryTags(msgs, 0, 50, true)
	if s, ok := msgs[0].Content.(string); ok {
		if len(s) >= 200+len("<thinking></thinking>done") {
			t.Errorf("thinking not truncated: len=%d", len(s))
		}
	}
}

func TestCompressHistoryTags_NonForce_SkipsEarly(t *testing.T) {
	// Reset with force first, then non-force calls should skip (count goes 1,2,3,4)
	CompressHistoryTags(nil, 0, 100, true) // reset to 0 → executes (modulo 0%5==0)
	msgs := []Message{{Role: "user", Content: "<history>unchanged</history>"}}
	CompressHistoryTags(msgs, 0, 10, false) // count=1, 1%5!=0 → skip
	if s, ok := msgs[0].Content.(string); ok {
		if !strings.Contains(s, "unchanged") {
			t.Error("expected content unchanged on non-force early skip")
		}
	}
}

// ── TrimMessagesHistory ───────────────────────────────────────────────────────

func TestTrimMessagesHistory_TrimsLongHistory(t *testing.T) {
	var history []Message
	for i := 0; i < 20; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		history = append(history, Message{Role: role, Content: strings.Repeat("y", 200)})
	}
	TrimMessagesHistory(&history, 1) // tiny contextWin to force trimming
	if len(history) >= 20 {
		t.Errorf("expected history to be trimmed, still %d messages", len(history))
	}
}

func TestTrimMessagesHistory_ShortHistoryUnchanged(t *testing.T) {
	history := []Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello"},
	}
	TrimMessagesHistory(&history, 200000) // large contextWin
	if len(history) != 2 {
		t.Errorf("short history changed: len=%d", len(history))
	}
}

// ── sanitizeLeadingUserMsg ────────────────────────────────────────────────────

func TestSanitizeLeadingUserMsg_TextBlock(t *testing.T) {
	msg := Message{
		Role:    "user",
		Content: []ContentBlock{{Type: "text", Text: "user question"}},
	}
	result := sanitizeLeadingUserMsg(msg)
	blocks, ok := result.Content.([]ContentBlock)
	if !ok || len(blocks) != 1 || blocks[0].Text != "user question" {
		t.Errorf("text block: got %v", result.Content)
	}
}

func TestSanitizeLeadingUserMsg_ToolResultBlock(t *testing.T) {
	msg := Message{
		Role: "user",
		Content: []ContentBlock{
			{Type: "tool_result", Content: "tool output"},
			{Type: "text", Text: "follow up"},
		},
	}
	result := sanitizeLeadingUserMsg(msg)
	blocks, ok := result.Content.([]ContentBlock)
	if !ok || len(blocks) != 1 {
		t.Fatalf("expected 1 merged block, got %v", result.Content)
	}
	if !strings.Contains(blocks[0].Text, "tool output") {
		t.Errorf("merged text: %q", blocks[0].Text)
	}
}

func TestSanitizeLeadingUserMsg_StringContent(t *testing.T) {
	msg := Message{Role: "user", Content: "plain string content"}
	result := sanitizeLeadingUserMsg(msg)
	// String content → ContentToBlocks("plain string content") → single text block
	if result.Content == nil {
		t.Error("content should not be nil")
	}
}

// ── minInt ────────────────────────────────────────────────────────────────────

func TestMinInt_ReturnsSmaller(t *testing.T) {
	if minInt(3, 7) != 3 {
		t.Error("minInt(3,7) should be 3")
	}
	if minInt(9, 2) != 2 {
		t.Error("minInt(9,2) should be 2")
	}
}

// ── Session constructors (pure init, no network) ──────────────────────────────

func TestNewClaudeSession_Basic(t *testing.T) {
	s := NewClaudeSession(map[string]any{"model": "claude-3-5-sonnet", "apikey": "k"})
	if s.IsNative() {
		t.Error("ClaudeSession should not be native")
	}
	if s.GetModel() != "claude-3-5-sonnet" {
		t.Errorf("model = %q", s.GetModel())
	}
	if s.getRawAsk() == nil {
		t.Error("rawAsk should be set")
	}
}

func TestNewOAISession_Basic(t *testing.T) {
	s := NewOAISession(map[string]any{"model": "gpt-5", "apikey": "k", "name": "oai-session"})
	if s.IsNative() {
		t.Error("OAISession should not be native")
	}
	if s.GetName() != "oai-session" {
		t.Errorf("name = %q", s.GetName())
	}
}

func TestNewNativeClaudeSession_IsNative(t *testing.T) {
	s := NewNativeClaudeSession(map[string]any{
		"model":  "claude-opus-4",
		"apikey": "sk-ant",
		"name":   "native-claude",
	})
	if !s.IsNative() {
		t.Error("NativeClaudeSession should be native")
	}
	if s.SessionID == "" {
		t.Error("SessionID should be auto-generated")
	}
	if s.AccountUUID == "" {
		t.Error("AccountUUID should be auto-generated")
	}
}

func TestNewNativeOAISession_IsNative(t *testing.T) {
	s := NewNativeOAISession(map[string]any{"model": "gpt-5", "apikey": "k"})
	if !s.IsNative() {
		t.Error("NativeOAISession should be native")
	}
}

// ── NativeToolClient.setSystem / GetBackendSession ────────────────────────────

func TestNativeToolClient_SetSystem(t *testing.T) {
	s := NewNativeClaudeSession(map[string]any{"model": "m", "apikey": "k"})
	tc := NewNativeToolClient(s)
	tc.setSystem("custom system prompt")
	if s.System == "" {
		t.Error("system should be set on backend session")
	}
	if !strings.Contains(s.System, "custom system prompt") {
		t.Errorf("system = %q", s.System)
	}
}

func TestNativeToolClient_GetBackendSession(t *testing.T) {
	s := NewNativeClaudeSession(map[string]any{"model": "m", "apikey": "k"})
	tc := NewNativeToolClient(s)
	if tc.GetBackendSession() != s {
		t.Error("GetBackendSession should return the original backend")
	}
}

// ── NewMixinSession ───────────────────────────────────────────────────────────

func TestNewMixinSession_NoLlmNos_Error(t *testing.T) {
	_, err := NewMixinSession(nil, map[string]any{})
	if err == nil {
		t.Error("expected error for missing llm_nos")
	}
}

func TestNewMixinSession_IndexOutOfRange_Error(t *testing.T) {
	s1 := NewClaudeSession(map[string]any{"name": "s1", "apikey": "k", "model": "m"})
	_, err := NewMixinSession([]SessionIface{s1}, map[string]any{
		"llm_nos": []any{float64(5)}, // index 5 out of range
	})
	if err == nil {
		t.Error("expected error for out-of-range index")
	}
}

func TestNewMixinSession_ByIndex_Success(t *testing.T) {
	s1 := NewClaudeSession(map[string]any{"name": "alice", "apikey": "k", "model": "m1"})
	s2 := NewOAISession(map[string]any{"name": "bob", "apikey": "k", "model": "m2"})
	ms, err := NewMixinSession([]SessionIface{s1, s2}, map[string]any{
		"llm_nos": []any{float64(0), float64(1)},
	})
	if err != nil {
		t.Fatalf("NewMixinSession: %v", err)
	}
	if ms.GetName() != "alice|bob" {
		t.Errorf("name = %q", ms.GetName())
	}
	if ms.IsNative() {
		t.Error("should not be native for text sessions")
	}
	if ms.GetModel() != "m1" {
		t.Errorf("model = %q", ms.GetModel())
	}
	if ms.GetContextWin() != 30000 {
		t.Errorf("contextWin = %d", ms.GetContextWin())
	}
}

func TestNewMixinSession_ByName_Success(t *testing.T) {
	s1 := NewClaudeSession(map[string]any{"name": "sessionA", "apikey": "k", "model": "mA"})
	s2 := NewOAISession(map[string]any{"name": "sessionB", "apikey": "k", "model": "mB"})
	ms, err := NewMixinSession([]SessionIface{s1, s2}, map[string]any{
		"llm_nos": []any{"sessionA", "sessionB"},
	})
	if err != nil {
		t.Fatalf("NewMixinSession by name: %v", err)
	}
	if !strings.Contains(ms.GetName(), "sessionA") {
		t.Errorf("name = %q", ms.GetName())
	}
}

func TestNewMixinSession_NameNotFound_Error(t *testing.T) {
	s1 := NewClaudeSession(map[string]any{"name": "s1", "apikey": "k", "model": "m"})
	_, err := NewMixinSession([]SessionIface{s1}, map[string]any{
		"llm_nos": []any{"nonexistent"},
	})
	if err == nil {
		t.Error("expected error for nonexistent session name")
	}
}

func TestNewMixinSession_MixedNative_Error(t *testing.T) {
	text := NewClaudeSession(map[string]any{"name": "t", "apikey": "k", "model": "m"})
	native := NewNativeClaudeSession(map[string]any{"name": "n", "apikey": "k", "model": "m"})
	_, err := NewMixinSession([]SessionIface{text, native}, map[string]any{
		"llm_nos": []any{float64(0), float64(1)},
	})
	if err == nil {
		t.Error("expected error for mixed native/text sessions")
	}
}

func TestMixinSession_SetSystemAndTools(t *testing.T) {
	s1 := NewClaudeSession(map[string]any{"name": "x", "apikey": "k", "model": "m"})
	ms, err := NewMixinSession([]SessionIface{s1}, map[string]any{
		"llm_nos": []any{float64(0)},
	})
	if err != nil {
		t.Fatal(err)
	}
	ms.SetSystem("sys prompt")
	if s1.System != "sys prompt" {
		t.Errorf("system not propagated: %q", s1.System)
	}
	tools := []Tool{{"name": "bash"}}
	ms.SetTools(tools)
	if len(s1.ToolsField) != 1 {
		t.Errorf("tools not propagated: %v", s1.ToolsField)
	}
}

func TestMixinSession_HistoryOps(t *testing.T) {
	s1 := NewClaudeSession(map[string]any{"name": "h", "apikey": "k", "model": "m"})
	ms, err := NewMixinSession([]SessionIface{s1}, map[string]any{
		"llm_nos": []any{float64(0)},
	})
	if err != nil {
		t.Fatal(err)
	}
	ms.AppendHistory(Message{Role: "user", Content: "hello"})
	h := ms.GetHistory()
	if len(h) != 1 {
		t.Errorf("history len = %d", len(h))
	}
	ms.SetHistory(nil)
	if len(ms.GetHistory()) != 0 {
		t.Error("expected empty history after SetHistory(nil)")
	}
}

// ── recordUsage ───────────────────────────────────────────────────────────────

func TestRecordUsage_Nil_EarlyReturn(t *testing.T) {
	// nil map → early return, no panic
	recordUsage(nil, "messages")
}

func TestRecordUsage_ChatCompletions(t *testing.T) {
	u := map[string]any{
		"prompt_tokens": float64(100),
		"prompt_tokens_details": map[string]any{
			"cached_tokens": float64(30),
		},
	}
	recordUsage(u, "chat_completions") // should not panic
}

func TestRecordUsage_Responses(t *testing.T) {
	u := map[string]any{
		"input_tokens": float64(50),
		"input_tokens_details": map[string]any{
			"cached_tokens": float64(10),
		},
	}
	recordUsage(u, "responses") // should not panic
}

func TestRecordUsage_ChatCompletions_NoDetails(t *testing.T) {
	// Missing prompt_tokens_details → cached=0
	u := map[string]any{"prompt_tokens": float64(10)}
	recordUsage(u, "chat_completions")
}

// ── sortedKeys ────────────────────────────────────────────────────────────────

func TestSortedKeys_EmptyMap(t *testing.T) {
	m := map[int]*string{}
	got := sortedKeys(m)
	if len(got) != 0 {
		t.Errorf("expected empty, got %v", got)
	}
}

func TestSortedKeys_AlreadySorted(t *testing.T) {
	a, b := "a", "b"
	m := map[int]*string{1: &a, 2: &b}
	got := sortedKeys(m)
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("already-sorted: got %v", got)
	}
}

func TestSortedKeys_NeedsSwap(t *testing.T) {
	// Keys in reverse order → triggers the inner swap loop
	a, b, c := "a", "b", "c"
	m := map[int]*string{3: &c, 1: &a, 2: &b}
	got := sortedKeys(m)
	want := []int{1, 2, 3}
	if len(got) != 3 {
		t.Fatalf("expected 3 keys, got %v", got)
	}
	for i, v := range want {
		if got[i] != v {
			t.Errorf("sortedKeys[%d]: got %d, want %d", i, got[i], v)
		}
	}
}

// ── CompressHistoryTags: ContentBlock slice paths ─────────────────────────────

func TestCompressHistoryTags_ContentBlock_ToolResult_Truncated(t *testing.T) {
	long := strings.Repeat("x", 300)
	msgs := []Message{
		{Role: "user", Content: []ContentBlock{
			{Type: "tool_result", Content: long},
		}},
	}
	CompressHistoryTags(msgs, 0, 50, true)
	blocks, ok := msgs[0].Content.([]ContentBlock)
	if !ok || len(blocks) == 0 {
		t.Fatal("expected ContentBlock slice")
	}
	if s, ok := blocks[0].Content.(string); ok {
		if len(s) >= 300 {
			t.Errorf("tool_result content not truncated: len=%d", len(s))
		}
	}
}

func TestCompressHistoryTags_ContentBlock_ToolUse_LongInput(t *testing.T) {
	long := strings.Repeat("y", 300)
	msgs := []Message{
		{Role: "assistant", Content: []ContentBlock{
			{Type: "tool_use", Input: map[string]any{"cmd": long}},
		}},
	}
	CompressHistoryTags(msgs, 0, 50, true)
	blocks, ok := msgs[0].Content.([]ContentBlock)
	if !ok || len(blocks) == 0 {
		t.Fatal("expected ContentBlock slice")
	}
	if v, ok := blocks[0].Input["cmd"].(string); ok {
		if len(v) >= 300 {
			t.Errorf("tool_use input not truncated: len=%d", len(v))
		}
	}
}

func TestCompressHistoryTags_ContentBlock_TextInSlice(t *testing.T) {
	long := "<history>" + strings.Repeat("z", 100) + "</history>tail"
	msgs := []Message{
		{Role: "assistant", Content: []ContentBlock{
			{Type: "text", Text: long},
		}},
	}
	CompressHistoryTags(msgs, 0, 50, true)
	blocks, ok := msgs[0].Content.([]ContentBlock)
	if !ok || len(blocks) == 0 {
		t.Fatal("expected ContentBlock slice")
	}
	if strings.Contains(blocks[0].Text, strings.Repeat("z", 50)) {
		t.Errorf("text in ContentBlock slice not compressed: %q", blocks[0].Text)
	}
}

func TestCompressHistoryTags_KeepRecentSkipsLast(t *testing.T) {
	// keepRecent=1 means the last message is not modified
	msgs := []Message{
		{Role: "user", Content: "<history>old content</history>"},
		{Role: "user", Content: "<history>recent content</history>"},
	}
	CompressHistoryTags(msgs, 1, 50, true)
	// msg[1] (last 1) should be unchanged
	if s, ok := msgs[1].Content.(string); ok {
		if !strings.Contains(s, "recent content") {
			t.Errorf("recent message should not be modified, got %q", s)
		}
	}
}

// ── ReloadMykeys – mtime changed and stat-fails paths ────────────────────────

func setupMykeyTest(t *testing.T, content []byte) (dir string) {
	t.Helper()
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mykey.json"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	mykeyMu.Lock()
	savedPath, savedMtime, savedCache := mykeyPath, mykeyMtime, mykeysCache
	mykeyPath, mykeyMtime, mykeysCache = "", 0, nil
	mykeyMu.Unlock()
	t.Cleanup(func() {
		mykeyMu.Lock()
		mykeyPath, mykeyMtime, mykeysCache = savedPath, savedMtime, savedCache
		mykeyMu.Unlock()
		os.Chdir(origDir)
	})
	return dir
}

func TestReloadMykeys_MtimeChanged_Reloads(t *testing.T) {
	dir := setupMykeyTest(t, []byte(`{"apikey":"first-key","model":"m1","name":"n1"}`))

	// First load sets mykeyPath and mykeyMtime
	mk1, changed1, err1 := ReloadMykeys()
	if err1 != nil || !changed1 || mk1["apikey"] != "first-key" {
		t.Fatalf("first load: changed=%v err=%v apikey=%v", changed1, err1, mk1["apikey"])
	}

	// Wait briefly so mtime will differ, then overwrite with new content
	time.Sleep(10 * time.Millisecond)
	newData := []byte(`{"apikey":"second-key","model":"m2","name":"n2"}`)
	if err := os.WriteFile(filepath.Join(dir, "mykey.json"), newData, 0o644); err != nil {
		t.Fatal(err)
	}

	// Second load: mtime changed → reload
	mk2, changed2, err2 := ReloadMykeys()
	if err2 != nil {
		t.Fatalf("second ReloadMykeys error: %v", err2)
	}
	if !changed2 {
		t.Error("expected changed=true when mtime changed")
	}
	if mk2["apikey"] != "second-key" {
		t.Errorf("apikey after reload = %v, want second-key", mk2["apikey"])
	}
}

func TestReloadMykeys_StatFails_ReturnsCached(t *testing.T) {
	cachedMap := map[string]any{"apikey": "cached-key"}

	mykeyMu.Lock()
	savedPath, savedMtime, savedCache := mykeyPath, mykeyMtime, mykeysCache
	mykeyPath = "/nonexistent/impossible/path/mykey.json"
	mykeyMtime = 12345
	mykeysCache = cachedMap
	mykeyMu.Unlock()
	t.Cleanup(func() {
		mykeyMu.Lock()
		mykeyPath, mykeyMtime, mykeysCache = savedPath, savedMtime, savedCache
		mykeyMu.Unlock()
	})

	mk, changed, err := ReloadMykeys()
	if err != nil {
		t.Errorf("expected no error when stat fails, got: %v", err)
	}
	if changed {
		t.Error("expected changed=false when stat fails")
	}
	if mk["apikey"] != "cached-key" {
		t.Errorf("expected cached map returned, got: %v", mk)
	}
}

// ── deepCopyTools – marshal error returns original ───────────────────────────

func TestDeepCopyTools_MarshalError_ReturnsOriginal(t *testing.T) {
	ch := make(chan int)
	tools := []Tool{{"name": "bad", "unsupported": ch}}
	got := deepCopyTools(tools)
	if got == nil {
		t.Fatal("expected original tools slice, got nil")
	}
	if len(got) != 1 {
		t.Errorf("expected 1 tool, got %d", len(got))
	}
}

// ── NativeToolClient.setSystem – empty extraSystem branch ────────────────────

func TestNativeToolClient_SetSystem_EmptyExtraSystem(t *testing.T) {
	// extraSystem="" → else branch: combined = tp only
	s := NewNativeClaudeSession(map[string]any{"model": "m", "apikey": "k"})
	tc := NewNativeToolClient(s)
	tc.setSystem("")
	if s.System == "" {
		t.Error("system should be set even with empty extraSystem")
	}
}

// ── sanitizeLeadingUserMsg – nil/empty content early return ──────────────────

func TestSanitizeLeadingUserMsg_NilContent_ReturnsUnchanged(t *testing.T) {
	msg := Message{Role: "user", Content: nil}
	got := sanitizeLeadingUserMsg(msg)
	if got.Content != nil {
		t.Errorf("expected Content=nil unchanged, got %v", got.Content)
	}
}

func TestSanitizeLeadingUserMsg_EmptyStringContent_ReturnsUnchanged(t *testing.T) {
	msg := Message{Role: "user", Content: ""}
	got := sanitizeLeadingUserMsg(msg)
	// ContentToBlocks("") = nil → early return with original msg
	if got.Role != "user" {
		t.Errorf("role changed: %q", got.Role)
	}
}

// ── TrimMessagesHistory – inner non-user skip loop ───────────────────────────

func TestTrimMessagesHistory_SkipsLeadingAssistantAfterPop(t *testing.T) {
	// Build a history where after popping the first user message, the next
	// is an assistant (non-user), which should also be popped by the inner loop.
	// Use a very small contextWin to force trimming.
	// Messages: [user1(large), assistant1, user2, assistant2, user3, ...]
	// After first outer pop of user1, inner loop skips assistant1 → lands on user2.
	bigContent := strings.Repeat("x", 3000)
	history := []Message{
		{Role: "user", Content: bigContent},
		{Role: "assistant", Content: "a1"},
		{Role: "user", Content: bigContent},
		{Role: "assistant", Content: "a2"},
		{Role: "user", Content: bigContent},
		{Role: "assistant", Content: "a3"},
		{Role: "user", Content: bigContent},
		{Role: "assistant", Content: "a4"},
		{Role: "user", Content: bigContent},
		{Role: "assistant", Content: "a5"},
	}
	TrimMessagesHistory(&history, 1) // tiny contextWin → force trimming
	// After trimming, first message must be user
	if len(history) > 0 && history[0].Role != "user" {
		t.Errorf("first message after trim should be user, got %q", history[0].Role)
	}
}

// ── cloneMap ──────────────────────────────────────────────────────────────────

func TestCloneMap_CopiesEntries(t *testing.T) {
	orig := map[string]any{"a": 1, "b": "hello"}
	cloned := cloneMap(orig)
	if len(cloned) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(cloned))
	}
	if cloned["a"] != 1 || cloned["b"] != "hello" {
		t.Errorf("cloneMap values incorrect: %v", cloned)
	}
}

func TestCloneMap_IsShallowCopy(t *testing.T) {
	orig := map[string]any{"key": "value"}
	cloned := cloneMap(orig)
	cloned["extra"] = "added"
	if _, ok := orig["extra"]; ok {
		t.Error("modifying clone should not affect original")
	}
}

func TestCloneMap_Empty(t *testing.T) {
	cloned := cloneMap(map[string]any{})
	if len(cloned) != 0 {
		t.Errorf("expected empty clone, got %v", cloned)
	}
}

// ── prepareOAITools ───────────────────────────────────────────────────────────

func TestPrepareOAITools_ChatMode_PassesThrough(t *testing.T) {
	tools := []Tool{
		{"type": "function", "function": map[string]any{"name": "my_tool", "description": "does stuff"}},
	}
	result := prepareOAITools(tools, "chat")
	if len(result) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(result))
	}
	if result[0]["type"] != "function" {
		t.Errorf("expected type=function, got %v", result[0]["type"])
	}
}

func TestPrepareOAITools_ResponsesMode_FlattensFunction(t *testing.T) {
	tools := []Tool{
		{"type": "function", "function": map[string]any{"name": "flat_tool", "description": "flat"}},
	}
	result := prepareOAITools(tools, "responses")
	if len(result) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(result))
	}
	if result[0]["name"] != "flat_tool" {
		t.Errorf("responses mode: expected name=flat_tool, got %v", result[0]["name"])
	}
	if result[0]["type"] != "function" {
		t.Errorf("responses mode: expected type=function, got %v", result[0]["type"])
	}
}

func TestPrepareOAITools_ResponsesMode_NoFunctionField_PassesThrough(t *testing.T) {
	tools := []Tool{
		{"type": "computer_use", "name": "computer"},
	}
	result := prepareOAITools(tools, "responses")
	if len(result) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(result))
	}
	if result[0]["type"] != "computer_use" {
		t.Errorf("non-function tool should pass through, got %v", result[0]["type"])
	}
}

func TestPrepareOAITools_EmptyTools(t *testing.T) {
	result := prepareOAITools([]Tool{}, "responses")
	if result != nil {
		t.Errorf("expected nil for empty tools, got %v", result)
	}
}

// ── toResponsesInput ──────────────────────────────────────────────────────────

func TestToResponsesInput_SimpleUserMessage(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": "hello"},
	}
	result := toResponsesInput(msgs)
	if len(result) != 1 {
		t.Fatalf("expected 1 message, got %d", len(result))
	}
	if result[0]["role"] != "user" {
		t.Errorf("role: got %v", result[0]["role"])
	}
}

func TestToResponsesInput_SystemBecomesDevice(t *testing.T) {
	msgs := []map[string]any{
		{"role": "system", "content": "be helpful"},
	}
	result := toResponsesInput(msgs)
	if len(result) != 1 {
		t.Fatalf("expected 1, got %d", len(result))
	}
	if result[0]["role"] != "developer" {
		t.Errorf("system role should become developer, got %v", result[0]["role"])
	}
}

func TestToResponsesInput_ToolRoleConverted(t *testing.T) {
	msgs := []map[string]any{
		{"role": "tool", "tool_call_id": "call_abc", "content": "result data"},
	}
	result := toResponsesInput(msgs)
	if len(result) != 1 {
		t.Fatalf("expected 1, got %d", len(result))
	}
	if result[0]["type"] != "function_call_output" {
		t.Errorf("tool role: expected function_call_output, got %v", result[0]["type"])
	}
	if result[0]["call_id"] != "call_abc" {
		t.Errorf("call_id: got %v", result[0]["call_id"])
	}
}

func TestToResponsesInput_AssistantUsesOutputText(t *testing.T) {
	msgs := []map[string]any{
		{"role": "assistant", "content": "my reply"},
	}
	result := toResponsesInput(msgs)
	if len(result) != 1 {
		t.Fatalf("expected 1, got %d", len(result))
	}
	parts, _ := result[0]["content"].([]map[string]any)
	if len(parts) == 0 {
		t.Fatal("expected content parts")
	}
	if parts[0]["type"] != "output_text" {
		t.Errorf("assistant content: expected output_text, got %v", parts[0]["type"])
	}
}

func TestToResponsesInput_EmptyStringContent_GetsPlaceholder(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": ""},
	}
	result := toResponsesInput(msgs)
	if len(result) != 1 {
		t.Fatalf("expected 1, got %d", len(result))
	}
	parts, _ := result[0]["content"].([]map[string]any)
	if len(parts) == 0 {
		t.Fatal("empty content should get placeholder part")
	}
	if parts[0]["text"] != "." {
		t.Errorf("empty content placeholder: got %v", parts[0]["text"])
	}
}

// ── addUserCacheMarkers ───────────────────────────────────────────────────────

func TestAddUserCacheMarkers_FewMessages_AllMarked(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": []map[string]any{{"type": "text", "text": "hi"}}},
	}
	addUserCacheMarkers(msgs)
	content := msgs[0]["content"].([]map[string]any)
	if _, ok := content[len(content)-1]["cache_control"]; !ok {
		t.Error("expected cache_control on last user content block")
	}
}

func TestAddUserCacheMarkers_ManyMessages_OnlyLast2(t *testing.T) {
	makeMsg := func(text string) map[string]any {
		return map[string]any{"role": "user", "content": []map[string]any{{"type": "text", "text": text}}}
	}
	msgs := []map[string]any{
		makeMsg("msg1"),
		{"role": "assistant", "content": "r1"},
		makeMsg("msg2"),
		{"role": "assistant", "content": "r2"},
		makeMsg("msg3"),
	}
	addUserCacheMarkers(msgs)
	// msg1 (idx 0) should NOT have cache_control
	c0 := msgs[0]["content"].([]map[string]any)
	if _, ok := c0[0]["cache_control"]; ok {
		t.Error("msg1 should not have cache_control (not in last 2)")
	}
	// msg3 (idx 4) SHOULD have cache_control
	c4 := msgs[4]["content"].([]map[string]any)
	if _, ok := c4[0]["cache_control"]; !ok {
		t.Error("msg3 should have cache_control (in last 2)")
	}
}

func TestAddUserCacheMarkers_NonSliceContent_Skipped(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": "plain string"},
	}
	// Should not panic
	addUserCacheMarkers(msgs)
}

// ── stampOAICacheMarkers ──────────────────────────────────────────────────────

func TestStampOAICacheMarkers_NonClaudeModel_NoOp(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": "hello"},
	}
	stampOAICacheMarkers(msgs, "gpt-4o")
	if _, ok := msgs[0]["cache_control"]; ok {
		t.Error("non-Claude model should not add cache_control")
	}
}

func TestStampOAICacheMarkers_ClaudeModel_StringContent(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": "hello"},
	}
	stampOAICacheMarkers(msgs, "claude-3-5-sonnet")
	// Content should be converted to []map[string]any with cache_control
	if _, ok := msgs[0]["content"].([]map[string]any); !ok {
		t.Error("string content should be promoted to block array")
	}
}

func TestStampOAICacheMarkers_ClaudeModel_BlockContent(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": []map[string]any{{"type": "text", "text": "hi"}}},
	}
	stampOAICacheMarkers(msgs, "anthropic/claude-3-opus")
	content := msgs[0]["content"].([]map[string]any)
	if _, ok := content[0]["cache_control"]; !ok {
		t.Error("block content should get cache_control")
	}
}

// ── injectSystemIntoFirstUser ─────────────────────────────────────────────────

func TestInjectSystemIntoFirstUser_InjectsBeforeFirstUser(t *testing.T) {
	msgs := []map[string]any{
		{"role": "user", "content": []map[string]any{{"type": "text", "text": "question"}}},
	}
	injectSystemIntoFirstUser(msgs, "SYSTEM PROMPT")
	blocks := msgs[0]["content"].([]map[string]any)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(blocks))
	}
	if blocks[0]["text"] != "SYSTEM PROMPT" {
		t.Errorf("first block should be system, got %v", blocks[0]["text"])
	}
}

func TestInjectSystemIntoFirstUser_NoUserMsg_NoOp(t *testing.T) {
	msgs := []map[string]any{
		{"role": "assistant", "content": "answer"},
	}
	injectSystemIntoFirstUser(msgs, "sys")
	// No user message → nothing injected
	if msgs[0]["role"] != "assistant" {
		t.Error("should not modify non-user messages")
	}
}

// ── applyClaudeThinking ───────────────────────────────────────────────────────

func TestApplyClaudeThinking_EmptyType_NoOp(t *testing.T) {
	s := &BaseSession{}
	payload := map[string]any{}
	applyClaudeThinking(s, payload)
	if _, ok := payload["thinking"]; ok {
		t.Error("empty ThinkingType should not add thinking key")
	}
}

func TestApplyClaudeThinking_EnabledWithBudget(t *testing.T) {
	s := &BaseSession{ThinkingType: "enabled", ThinkingBudget: 1000}
	payload := map[string]any{}
	applyClaudeThinking(s, payload)
	thinking, ok := payload["thinking"].(map[string]any)
	if !ok {
		t.Fatal("expected thinking key")
	}
	if thinking["budget_tokens"] != 1000 {
		t.Errorf("budget_tokens: got %v", thinking["budget_tokens"])
	}
}

func TestApplyClaudeThinking_EnabledZeroBudget_NoThinking(t *testing.T) {
	s := &BaseSession{ThinkingType: "enabled", ThinkingBudget: 0}
	payload := map[string]any{}
	applyClaudeThinking(s, payload)
	if _, ok := payload["thinking"]; ok {
		t.Error("enabled with zero budget should not add thinking key")
	}
}

func TestApplyClaudeThinking_NonEnabledType(t *testing.T) {
	s := &BaseSession{ThinkingType: "disabled"}
	payload := map[string]any{}
	applyClaudeThinking(s, payload)
	thinking, ok := payload["thinking"].(map[string]any)
	if !ok {
		t.Fatal("expected thinking key for non-enabled type")
	}
	if thinking["type"] != "disabled" {
		t.Errorf("thinking type: got %v", thinking["type"])
	}
}

// ── ensureThinkingBlocks ──────────────────────────────────────────────────────

func TestEnsureThinkingBlocks_AssistantWithoutThinking_InjectsBlock(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: []ContentBlock{{Type: "text", Text: "answer"}}},
	}
	result := ensureThinkingBlocks(msgs)
	blocks, ok := result[1].Content.([]ContentBlock)
	if !ok {
		t.Fatal("content should be []ContentBlock")
	}
	if blocks[0].Type != "thinking" {
		t.Errorf("first block should be thinking, got %q", blocks[0].Type)
	}
}

func TestEnsureThinkingBlocks_AlreadyHasThinking_NoChange(t *testing.T) {
	msgs := []Message{
		{Role: "assistant", Content: []ContentBlock{
			{Type: "thinking", Thinking: "...", Signature: "sig"},
			{Type: "text", Text: "answer"},
		}},
	}
	result := ensureThinkingBlocks(msgs)
	blocks := result[0].Content.([]ContentBlock)
	if len(blocks) != 2 {
		t.Errorf("should not inject extra block, got %d", len(blocks))
	}
}

func TestEnsureThinkingBlocks_UserMsg_Skipped(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "hi"},
	}
	result := ensureThinkingBlocks(msgs)
	if result[0].Content != "hi" {
		t.Errorf("user message should not be modified")
	}
}

// ── joinNonEmpty ──────────────────────────────────────────────────────────────

func TestJoinNonEmpty_SkipsEmpty(t *testing.T) {
	result := joinNonEmpty([]string{"a", "", "b"}, "-")
	if result != "a-b" {
		t.Errorf("got %q, want %q", result, "a-b")
	}
}

func TestJoinNonEmpty_AllEmpty(t *testing.T) {
	result := joinNonEmpty([]string{"", ""}, ",")
	if result != "" {
		t.Errorf("got %q, want empty", result)
	}
}

// ── parseMixedResponse — uncovered branches ───────────────────────────────────

func TestParseMixedResponse_WeakXML_BacktickBlock_Parsed(t *testing.T) {
	// weaktoolstr ends with code block (backticks), body contains valid JSON
	c := &ToolClient{}
	text := "some text<tool_use>{\"name\":\"foo\",\"arguments\":{\"x\":1}}```\nmore"
	got := c.parseMixedResponse(text)
	// The backtick path: weaktoolstr doesn't end with }, tries ``` split
	// If extracted JSON is valid → toolcall found; if not → no toolcall
	_ = got // verify no panic; coverage is the goal
}

func TestParseMixedResponse_WeakXML_NoJSON_FallsBackToText(t *testing.T) {
	// <tool_use> but weaktoolstr has no } ending and no backticks → jsonStr=""
	// → else { remaining = parts[0] }
	c := &ToolClient{}
	text := "prefix text<tool_use>invalid content here without closing brace"
	got := c.parseMixedResponse(text)
	if len(got.ToolCalls) != 0 {
		t.Errorf("expected no tool calls for no-JSON weak XML, got %d", len(got.ToolCalls))
	}
	// remaining should be prefix text
	if got.Content != "prefix text" {
		t.Errorf("expected 'prefix text', got %q", got.Content)
	}
}

// ── toResponsesInput — slice content ─────────────────────────────────────────

func TestToResponsesInput_SliceContent_TextBlocks(t *testing.T) {
	msgs := []map[string]any{
		{
			"role": "user",
			"content": []map[string]any{
				{"type": "text", "text": "hello from slice"},
			},
		},
	}
	got := toResponsesInput(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1 result, got %d", len(got))
	}
	content, _ := got[0]["content"].([]map[string]any)
	if len(content) == 0 || content[0]["text"] != "hello from slice" {
		t.Errorf("unexpected content: %v", got[0]["content"])
	}
}

func TestToResponsesInput_SliceContent_UnknownType_GetsPlaceholder(t *testing.T) {
	// content block with unknown type → skipped → parts empty → placeholder added
	msgs := []map[string]any{
		{
			"role": "user",
			"content": []map[string]any{
				{"type": "image", "source": "data:..."},
			},
		},
	}
	got := toResponsesInput(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1 result, got %d", len(got))
	}
	content, _ := got[0]["content"].([]map[string]any)
	if len(content) != 1 || content[0]["text"] != "." {
		t.Errorf("expected placeholder '.', got %v", got[0]["content"])
	}
}

func TestToResponsesInput_SliceContent_EmptyText_GetsPlaceholder(t *testing.T) {
	// content block with type=text but empty text → skipped → placeholder
	msgs := []map[string]any{
		{
			"role": "user",
			"content": []map[string]any{
				{"type": "text", "text": ""},
			},
		},
	}
	got := toResponsesInput(msgs)
	if len(got) != 1 {
		t.Fatalf("expected 1 result, got %d", len(got))
	}
	content, _ := got[0]["content"].([]map[string]any)
	if len(content) != 1 || content[0]["text"] != "." {
		t.Errorf("expected placeholder '.', got %v", got[0]["content"])
	}
}

// ── str — non-string type fallback ────────────────────────────────────────────

func TestStr_Nil_ReturnsEmpty(t *testing.T) {
	got := str(nil)
	if got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

func TestStr_StringValue_ReturnsString(t *testing.T) {
	got := str("hello")
	if got != "hello" {
		t.Errorf("got %q, want 'hello'", got)
	}
}

func TestStr_IntValue_FormatsAsString(t *testing.T) {
	got := str(42)
	if got != "42" {
		t.Errorf("got %q, want '42'", got)
	}
}
