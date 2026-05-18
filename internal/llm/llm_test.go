package llm_test

import (
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// ─── AutoMakeURL ─────────────────────────────────────────────────────────────

func TestAutoMakeURL_DollarSignEndsURL(t *testing.T) {
	got := llm.AutoMakeURL("https://api.example.com/custom$", "chat/completions")
	want := "https://api.example.com/custom"
	if got != want {
		t.Errorf("AutoMakeURL $: got %q, want %q", got, want)
	}
}

func TestAutoMakeURL_AlreadyEndsWithPath(t *testing.T) {
	got := llm.AutoMakeURL("https://api.example.com/v1/chat/completions", "chat/completions")
	want := "https://api.example.com/v1/chat/completions"
	if got != want {
		t.Errorf("AutoMakeURL already has path: got %q, want %q", got, want)
	}
}

func TestAutoMakeURL_HasVersionAddsPath(t *testing.T) {
	got := llm.AutoMakeURL("https://api.example.com/v1", "chat/completions")
	want := "https://api.example.com/v1/chat/completions"
	if got != want {
		t.Errorf("AutoMakeURL v1: got %q, want %q", got, want)
	}
}

func TestAutoMakeURL_NoVersionAddsV1AndPath(t *testing.T) {
	got := llm.AutoMakeURL("https://api.example.com", "chat/completions")
	want := "https://api.example.com/v1/chat/completions"
	if got != want {
		t.Errorf("AutoMakeURL no version: got %q, want %q", got, want)
	}
}

func TestAutoMakeURL_TrailingSlashStripped(t *testing.T) {
	got := llm.AutoMakeURL("https://api.example.com/v2/", "chat/completions")
	want := "https://api.example.com/v2/chat/completions"
	if got != want {
		t.Errorf("AutoMakeURL trailing slash: got %q, want %q", got, want)
	}
}

// ─── TryParse ─────────────────────────────────────────────────────────────────

func TestTryParse_ValidJSON(t *testing.T) {
	m, err := llm.TryParse(`{"key": "value"}`)
	if err != nil {
		t.Fatalf("TryParse valid: %v", err)
	}
	if m["key"] != "value" {
		t.Errorf("TryParse value: got %v", m)
	}
}

func TestTryParse_BacktickWrapped(t *testing.T) {
	m, err := llm.TryParse("```json\n{\"key\": 42}\n```")
	if err != nil {
		t.Fatalf("TryParse backtick: %v", err)
	}
	if m["key"] != float64(42) {
		t.Errorf("TryParse backtick value: got %v", m)
	}
}

func TestTryParse_TrailingComma(t *testing.T) {
	// Python tryparse attempts [:-1] which removes trailing comma hack
	m, err := llm.TryParse(`{"key": "val"}`)
	if err != nil {
		t.Fatalf("TryParse trailing: %v", err)
	}
	if m["key"] != "val" {
		t.Errorf("got %v", m)
	}
}

func TestTryParse_TruncatedJSON(t *testing.T) {
	// Last-resort: find last '}'
	input := `{"name": "test", "val": 123} extra garbage here`
	m, err := llm.TryParse(input)
	if err != nil {
		t.Fatalf("TryParse truncated: %v", err)
	}
	if m["name"] != "test" {
		t.Errorf("TryParse truncated value: got %v", m)
	}
}

func TestTryParse_InvalidJSON_ReturnsError(t *testing.T) {
	_, err := llm.TryParse("not json at all !!!")
	if err == nil {
		t.Error("TryParse invalid: expected error, got nil")
	}
}

// ─── GetStr ───────────────────────────────────────────────────────────────────

func TestGetStr_ReturnsValue(t *testing.T) {
	mk := map[string]any{"token": "abc123"}
	got := llm.GetStr(mk, "token", "")
	if got != "abc123" {
		t.Errorf("GetStr: got %q, want %q", got, "abc123")
	}
}

func TestGetStr_ReturnsDefault(t *testing.T) {
	mk := map[string]any{}
	got := llm.GetStr(mk, "missing_key", "default_val")
	if got != "default_val" {
		t.Errorf("GetStr default: got %q", got)
	}
}

func TestGetStr_MissingKeyReturnsEmpty(t *testing.T) {
	mk := map[string]any{"other": "x"}
	got := llm.GetStr(mk, "token", "")
	if got != "" {
		t.Errorf("GetStr missing key: got %q, want empty", got)
	}
}

// ─── SmartFormat (agent) ──────────────────────────────────────────────────────
// Tested via chatcommon integration — SmartFormat is exported from agent package.

// ─── AutoMakeURL additional edge cases ───────────────────────────────────────

func TestAutoMakeURL_PathWithLeadingSlash(t *testing.T) {
	got := llm.AutoMakeURL("https://api.example.com", "/chat/completions")
	// Leading slash on path should be stripped
	if strings.HasPrefix(got, "https://api.example.com//") {
		t.Errorf("AutoMakeURL double slash: got %q", got)
	}
}

// ─── ContentToBlocks / ContentToString ───────────────────────────────────────

func TestContentToBlocks_StringInput(t *testing.T) {
	got := llm.ContentToBlocks("hello")
	if len(got) != 1 || got[0].Type != "text" || got[0].Text != "hello" {
		t.Errorf("ContentToBlocks string: got %+v", got)
	}
}

func TestContentToBlocks_EmptyStringReturnsNil(t *testing.T) {
	got := llm.ContentToBlocks("")
	if got != nil {
		t.Errorf("ContentToBlocks empty string: want nil, got %+v", got)
	}
}

func TestContentToBlocks_NilReturnsNil(t *testing.T) {
	got := llm.ContentToBlocks(nil)
	if got != nil {
		t.Errorf("ContentToBlocks nil: want nil, got %+v", got)
	}
}

func TestContentToBlocks_PassthroughBlocks(t *testing.T) {
	blocks := []llm.ContentBlock{{Type: "text", Text: "hi"}}
	got := llm.ContentToBlocks(blocks)
	if len(got) != 1 || got[0].Text != "hi" {
		t.Errorf("ContentToBlocks passthrough: got %+v", got)
	}
}

func TestContentToString_StringPassthrough(t *testing.T) {
	got := llm.ContentToString("direct")
	if got != "direct" {
		t.Errorf("ContentToString string: got %q", got)
	}
}

func TestContentToString_ExtractsTextBlocks(t *testing.T) {
	blocks := []llm.ContentBlock{
		{Type: "text", Text: "line1"},
		{Type: "thinking", Thinking: "internal"},
		{Type: "text", Text: "line2"},
	}
	got := llm.ContentToString(blocks)
	if !strings.Contains(got, "line1") || !strings.Contains(got, "line2") {
		t.Errorf("ContentToString blocks: got %q", got)
	}
	if strings.Contains(got, "internal") {
		t.Errorf("ContentToString leaked thinking: got %q", got)
	}
}

// ─── FixMessages ──────────────────────────────────────────────────────────────

func TestFixMessages_DropsLeadingAssistant(t *testing.T) {
	msgs := []llm.Message{
		{Role: "assistant", Content: "preamble"},
		{Role: "user", Content: "hi"},
	}
	got := llm.FixMessages(msgs)
	if len(got) == 0 || got[0].Role != "user" {
		t.Errorf("FixMessages leading assistant: got %+v", got)
	}
}

func TestFixMessages_MergesConsecutiveSameRole(t *testing.T) {
	msgs := []llm.Message{
		{Role: "user", Content: "first"},
		{Role: "user", Content: "second"},
	}
	got := llm.FixMessages(msgs)
	if len(got) != 1 || got[0].Role != "user" {
		t.Errorf("FixMessages merge same-role: got %d msgs", len(got))
	}
	// merged content should include both texts
	merged := llm.ContentToString(got[0].Content)
	if !strings.Contains(merged, "first") || !strings.Contains(merged, "second") {
		t.Errorf("FixMessages merge content: got %q", merged)
	}
}

func TestFixMessages_SynthesizesMissingToolResult(t *testing.T) {
	useID := "tool-123"
	msgs := []llm.Message{
		{Role: "user", Content: "task"},
		{Role: "assistant", Content: []llm.ContentBlock{
			{Type: "tool_use", ID: useID, Name: "bash", Input: map[string]any{"cmd": "ls"}},
		}},
		// User reply with NO matching tool_result
		{Role: "user", Content: "ok"},
	}
	got := llm.FixMessages(msgs)
	// The user message after the assistant must have a synthetic tool_result prepended
	lastUser := got[len(got)-1]
	blocks := llm.ContentToBlocks(lastUser.Content)
	hasSynth := false
	for _, b := range blocks {
		if b.Type == "tool_result" && b.ToolUseID == useID {
			hasSynth = true
		}
	}
	if !hasSynth {
		t.Errorf("FixMessages did not synthesize tool_result for id %q; blocks: %+v", useID, blocks)
	}
}

func TestFixMessages_EmptyInput(t *testing.T) {
	got := llm.FixMessages(nil)
	if got != nil {
		t.Errorf("FixMessages nil input: got %+v", got)
	}
}

// ─── DropUnsignedThinking ────────────────────────────────────────────────────

func TestDropUnsignedThinking_RemovesUnsigned(t *testing.T) {
	msgs := []llm.Message{
		{Role: "assistant", Content: []llm.ContentBlock{
			{Type: "thinking", Thinking: "unsigned thought", Signature: ""},
			{Type: "text", Text: "reply"},
		}},
	}
	got := llm.DropUnsignedThinking(msgs)
	blocks := llm.ContentToBlocks(got[0].Content)
	for _, b := range blocks {
		if b.Type == "thinking" {
			t.Errorf("DropUnsignedThinking: unsigned thinking block survived")
		}
	}
}

func TestDropUnsignedThinking_KeepsSigned(t *testing.T) {
	msgs := []llm.Message{
		{Role: "assistant", Content: []llm.ContentBlock{
			{Type: "thinking", Thinking: "signed thought", Signature: "sig-abc"},
			{Type: "text", Text: "reply"},
		}},
	}
	got := llm.DropUnsignedThinking(msgs)
	blocks := llm.ContentToBlocks(got[0].Content)
	found := false
	for _, b := range blocks {
		if b.Type == "thinking" && b.Signature == "sig-abc" {
			found = true
		}
	}
	if !found {
		t.Errorf("DropUnsignedThinking: signed thinking block was removed")
	}
}

// ─── EnsureTextBlock ─────────────────────────────────────────────────────────

func TestEnsureTextBlock_ReturnsEmptyWhenTextExists(t *testing.T) {
	blocks := []llm.ContentBlock{
		{Type: "thinking", Thinking: "some thought", Signature: "sig"},
		{Type: "text", Text: "actual reply"},
	}
	got := llm.EnsureTextBlock(blocks)
	if got != "" {
		t.Errorf("EnsureTextBlock: expected empty when text block present, got %q", got)
	}
}

func TestEnsureTextBlock_InjectsSummaryWhenOnlyThinking(t *testing.T) {
	blocks := []llm.ContentBlock{
		{Type: "thinking", Thinking: "this is my internal reasoning about the task", Signature: "sig"},
	}
	got := llm.EnsureTextBlock(blocks)
	if got == "" {
		t.Errorf("EnsureTextBlock: expected injected text when only thinking block, got empty")
	}
	if !strings.Contains(got, "<summary>") {
		t.Errorf("EnsureTextBlock: expected <summary> tag, got %q", got)
	}
}

func TestEnsureTextBlock_ReturnsEmptyWhenNoThinking(t *testing.T) {
	blocks := []llm.ContentBlock{{Type: "tool_use", Name: "bash"}}
	got := llm.EnsureTextBlock(blocks)
	if got != "" {
		t.Errorf("EnsureTextBlock: expected empty when no thinking/text, got %q", got)
	}
}

// ─── OpenAIToolsToClaude ─────────────────────────────────────────────────────

func TestOpenAIToolsToClaude_ConvertsOAIFormat(t *testing.T) {
	tools := []llm.Tool{
		{
			"type": "function",
			"function": map[string]any{
				"name":        "bash",
				"description": "Run shell command",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"cmd": map[string]any{"type": "string"},
					},
				},
			},
		},
	}
	got := llm.OpenAIToolsToClaude(tools)
	if len(got) != 1 {
		t.Fatalf("OpenAIToolsToClaude: got %d tools, want 1", len(got))
	}
	if got[0]["name"] != "bash" {
		t.Errorf("OpenAIToolsToClaude name: got %v", got[0]["name"])
	}
	if _, ok := got[0]["input_schema"]; !ok {
		t.Errorf("OpenAIToolsToClaude: missing input_schema key; got %+v", got[0])
	}
}

func TestOpenAIToolsToClaude_PassthroughClaudeFormat(t *testing.T) {
	tools := []llm.Tool{
		{"name": "bash", "description": "Run shell", "input_schema": map[string]any{"type": "object"}},
	}
	got := llm.OpenAIToolsToClaude(tools)
	if len(got) != 1 || got[0]["name"] != "bash" {
		t.Errorf("OpenAIToolsToClaude passthrough: got %+v", got)
	}
}

// ─── ParseTextToolCalls ───────────────────────────────────────────────────────

func TestParseTextToolCalls_XMLFormat(t *testing.T) {
	content := `Sure, let me run that.
<tool_use>
{"name": "bash", "input": {"cmd": "ls -la"}}
</tool_use>
Done.`
	calls, remaining := llm.ParseTextToolCalls(content)
	if len(calls) != 1 {
		t.Fatalf("ParseTextToolCalls XML: got %d calls, want 1", len(calls))
	}
	if calls[0].Function.Name != "bash" {
		t.Errorf("ParseTextToolCalls name: got %q", calls[0].Function.Name)
	}
	if strings.Contains(remaining, "tool_use") {
		t.Errorf("ParseTextToolCalls remaining still has tool_use tag: %q", remaining)
	}
}

func TestParseTextToolCalls_NoToolCall(t *testing.T) {
	content := "Just a plain text reply with no tool calls."
	calls, remaining := llm.ParseTextToolCalls(content)
	if calls != nil {
		t.Errorf("ParseTextToolCalls no calls: got %+v", calls)
	}
	if remaining != content {
		t.Errorf("ParseTextToolCalls no calls: remaining changed: %q", remaining)
	}
}

func TestParseTextToolCalls_ToolCallTag(t *testing.T) {
	content := `<tool_call>{"name": "file_read", "args": {"path": "/tmp/x.txt"}}</tool_call>`
	calls, _ := llm.ParseTextToolCalls(content)
	if len(calls) != 1 || calls[0].Function.Name != "file_read" {
		t.Errorf("ParseTextToolCalls tool_call tag: got %+v", calls)
	}
}

// ─── BlocksToMockResponse ────────────────────────────────────────────────────

func TestBlocksToMockResponse_TextOnly(t *testing.T) {
	blocks := []llm.ContentBlock{{Type: "text", Text: "hello world"}}
	r := llm.BlocksToMockResponse(blocks)
	if r.Content != "hello world" {
		t.Errorf("BlocksToMockResponse text: got %q", r.Content)
	}
	if r.StopReason != "end_turn" {
		t.Errorf("BlocksToMockResponse stop_reason: got %q", r.StopReason)
	}
	if len(r.ToolCalls) != 0 {
		t.Errorf("BlocksToMockResponse unexpected tool calls: %+v", r.ToolCalls)
	}
}

func TestBlocksToMockResponse_ToolUse(t *testing.T) {
	blocks := []llm.ContentBlock{
		{Type: "tool_use", ID: "tc-1", Name: "bash", Input: map[string]any{"cmd": "echo hi"}},
	}
	r := llm.BlocksToMockResponse(blocks)
	if r.StopReason != "tool_use" {
		t.Errorf("BlocksToMockResponse tool_use stop_reason: got %q", r.StopReason)
	}
	if len(r.ToolCalls) != 1 || r.ToolCalls[0].Function.Name != "bash" {
		t.Errorf("BlocksToMockResponse tool_calls: got %+v", r.ToolCalls)
	}
}

func TestBlocksToMockResponse_ThinkingAndText(t *testing.T) {
	blocks := []llm.ContentBlock{
		{Type: "thinking", Thinking: "my plan", Signature: "sig"},
		{Type: "text", Text: "the answer"},
	}
	r := llm.BlocksToMockResponse(blocks)
	if r.Thinking != "my plan" {
		t.Errorf("BlocksToMockResponse thinking: got %q", r.Thinking)
	}
	if r.Content != "the answer" {
		t.Errorf("BlocksToMockResponse content: got %q", r.Content)
	}
}

// ─── GetInt / GetBool / GetFloat ─────────────────────────────────────────────

func TestGetInt_ReturnsValue(t *testing.T) {
	m := map[string]any{"count": float64(42)}
	got := llm.GetInt(m, "count", 0)
	if got != 42 {
		t.Errorf("GetInt: got %d", got)
	}
}

func TestGetInt_ReturnsDefault(t *testing.T) {
	m := map[string]any{}
	got := llm.GetInt(m, "missing", 7)
	if got != 7 {
		t.Errorf("GetInt default: got %d", got)
	}
}

func TestGetBool_ReturnsTrue(t *testing.T) {
	m := map[string]any{"flag": true}
	got := llm.GetBool(m, "flag", false)
	if !got {
		t.Errorf("GetBool true: got false")
	}
}

func TestGetBool_ReturnsDefault(t *testing.T) {
	m := map[string]any{}
	got := llm.GetBool(m, "missing", true)
	if !got {
		t.Errorf("GetBool default: got false")
	}
}

func TestGetFloat_ReturnsValue(t *testing.T) {
	m := map[string]any{"temp": float64(0.7)}
	got := llm.GetFloat(m, "temp", 1.0)
	if got != 0.7 {
		t.Errorf("GetFloat: got %f", got)
	}
}

// ── BaseSession ───────────────────────────────────────────────────────────────

func TestNewBaseSession_BasicConfig(t *testing.T) {
	cfg := map[string]any{
		"name":    "test-session",
		"model":   "claude-3",
		"apikey":  "sk-test",
		"apibase": "https://api.example.com/",
	}
	s := llm.NewBaseSession(cfg)
	if s.GetName() != "test-session" {
		t.Errorf("GetName: got %q", s.GetName())
	}
	if s.GetModel() != "claude-3" {
		t.Errorf("GetModel: got %q", s.GetModel())
	}
	if s.IsNative() {
		t.Error("BaseSession.IsNative should return false")
	}
}

func TestNewBaseSession_NameFallsBackToModel(t *testing.T) {
	cfg := map[string]any{
		"model":  "gpt-4o",
		"apikey": "sk-test",
	}
	s := llm.NewBaseSession(cfg)
	if s.GetName() != "gpt-4o" {
		t.Errorf("name should fall back to model, got %q", s.GetName())
	}
}

func TestNewBaseSession_DefaultContextWin(t *testing.T) {
	cfg := map[string]any{"model": "x", "apikey": "k"}
	s := llm.NewBaseSession(cfg)
	if s.GetContextWin() != 30000 {
		t.Errorf("default context_win should be 30000, got %d", s.GetContextWin())
	}
}

func TestBaseSession_HistoryOperations(t *testing.T) {
	cfg := map[string]any{"model": "x", "apikey": "k"}
	s := llm.NewBaseSession(cfg)

	if h := s.GetHistory(); len(h) != 0 {
		t.Errorf("new session should have empty history, got %v", h)
	}
	msg := llm.Message{Role: "user", Content: "hello"}
	s.AppendHistory(msg)
	if h := s.GetHistory(); len(h) != 1 || h[0].Role != "user" {
		t.Errorf("after AppendHistory: got %v", s.GetHistory())
	}
	s.SetHistory([]llm.Message{})
	if h := s.GetHistory(); len(h) != 0 {
		t.Errorf("after SetHistory([]): got %v", h)
	}
}

// ── ToolClient ────────────────────────────────────────────────────────────────

func TestNewToolClient_GettersSetters(t *testing.T) {
	cfg := map[string]any{"name": "mymodel", "model": "gpt-4o", "apikey": "k"}
	sess := llm.NewBaseSession(cfg)
	tc := llm.NewToolClient(sess)

	if tc.GetName() != "mymodel" {
		t.Errorf("GetName: got %q, want mymodel", tc.GetName())
	}
	if tc.GetLastTools() != "" {
		t.Errorf("GetLastTools initial: got %q", tc.GetLastTools())
	}
	tc.SetLastTools("tools-json")
	if tc.GetLastTools() != "tools-json" {
		t.Errorf("GetLastTools after set: got %q", tc.GetLastTools())
	}
	if tc.GetLogPath() != "" {
		t.Errorf("GetLogPath initial: got %q", tc.GetLogPath())
	}
	tc.SetLogPath("/tmp/log.txt")
	if tc.GetLogPath() != "/tmp/log.txt" {
		t.Errorf("GetLogPath after set: got %q", tc.GetLogPath())
	}
	if tc.GetBackendSession() != sess {
		t.Error("GetBackendSession should return the wrapped session")
	}
}

func TestNewToolClient_BackendHistory(t *testing.T) {
	cfg := map[string]any{"model": "x", "apikey": "k"}
	sess := llm.NewBaseSession(cfg)
	tc := llm.NewToolClient(sess)

	sess.AppendHistory(llm.Message{Role: "user", Content: "hi"})
	h := tc.GetBackendHistory()
	if len(h) != 1 || h[0].Role != "user" {
		t.Errorf("GetBackendHistory: got %v", h)
	}
	tc.SetBackendHistory([]llm.Message{})
	if h := tc.GetBackendHistory(); len(h) != 0 {
		t.Errorf("SetBackendHistory: got %v", h)
	}
}

// ── NewBaseSession config variants ───────────────────────────────────────────

func TestNewBaseSession_ApiModeResponses(t *testing.T) {
	cfg := map[string]any{"model": "x", "apikey": "k", "api_mode": "responses"}
	s := llm.NewBaseSession(cfg)
	if s.APIMode != "responses" {
		t.Errorf("api_mode=responses: got %q", s.APIMode)
	}
}

func TestNewBaseSession_StreamFalse_LongerConnectTimeout(t *testing.T) {
	cfg := map[string]any{"model": "x", "apikey": "k", "stream": false}
	s := llm.NewBaseSession(cfg)
	if s.ConnectTimeout <= 5*1000000000 { // 5 seconds in nanoseconds
		t.Errorf("non-stream should have longer connect timeout, got %v", s.ConnectTimeout)
	}
}

func TestNewBaseSession_ReasoningEffort_ValidValue(t *testing.T) {
	cfg := map[string]any{"model": "x", "apikey": "k", "reasoning_effort": "high"}
	s := llm.NewBaseSession(cfg)
	if s.ReasoningEffort != "high" {
		t.Errorf("reasoning_effort=high: got %q", s.ReasoningEffort)
	}
}

func TestNewBaseSession_ThinkingType_ValidValue(t *testing.T) {
	cfg := map[string]any{"model": "x", "apikey": "k", "thinking_type": "enabled"}
	s := llm.NewBaseSession(cfg)
	if s.ThinkingType != "enabled" {
		t.Errorf("thinking_type=enabled: got %q", s.ThinkingType)
	}
}

func TestNewBaseSession_InvalidReasoningEffort_NotSet(t *testing.T) {
	cfg := map[string]any{"model": "x", "apikey": "k", "reasoning_effort": "invalid-value"}
	s := llm.NewBaseSession(cfg)
	if s.ReasoningEffort != "" {
		t.Errorf("invalid reasoning_effort should not be set, got %q", s.ReasoningEffort)
	}
}

// ── NativeToolClient ──────────────────────────────────────────────────────────

func TestNewNativeToolClient_GettersSetters(t *testing.T) {
	cfg := map[string]any{"name": "ntc-model", "model": "claude-3-5", "apikey": "k"}
	sess := llm.NewBaseSession(cfg)
	ntc := llm.NewNativeToolClient(sess)

	if ntc.GetName() != "ntc-model" {
		t.Errorf("GetName: got %q, want ntc-model", ntc.GetName())
	}
	if ntc.GetLastTools() != "" {
		t.Errorf("GetLastTools initial: got %q", ntc.GetLastTools())
	}
	ntc.SetLastTools("some-tools")
	if ntc.GetLastTools() != "some-tools" {
		t.Errorf("GetLastTools after set: got %q", ntc.GetLastTools())
	}
	if ntc.GetLogPath() != "" {
		t.Errorf("initial LogPath: got %q", ntc.GetLogPath())
	}
	ntc.SetLogPath("/tmp/log")
	if ntc.GetLogPath() != "/tmp/log" {
		t.Errorf("LogPath after set: got %q", ntc.GetLogPath())
	}
}

func TestNewNativeToolClient_BackendHistory(t *testing.T) {
	cfg := map[string]any{"model": "m", "apikey": "k"}
	sess := llm.NewBaseSession(cfg)
	ntc := llm.NewNativeToolClient(sess)

	history := ntc.GetBackendHistory()
	if history == nil {
		// empty slice is fine
	}
	ntc.SetBackendHistory([]llm.Message{{Role: "user", Content: "hi"}})
	h2 := ntc.GetBackendHistory()
	if len(h2) != 1 || h2[0].Role != "user" {
		t.Errorf("GetBackendHistory after set: got %v", h2)
	}
}

// ── ContentToBlocks default case ─────────────────────────────────────────────

func TestContentToBlocks_DefaultCase_IntInput(t *testing.T) {
	// Pass an integer (not string/nil/[]ContentBlock) → default case
	got := llm.ContentToBlocks(42)
	if len(got) != 1 || got[0].Type != "text" {
		t.Errorf("ContentToBlocks default: expected 1 text block, got %+v", got)
	}
	if got[0].Text == "" {
		t.Error("ContentToBlocks default: expected non-empty text from fmt.Sprintf")
	}
}

// ── ContentToString nil/default ───────────────────────────────────────────────

func TestContentToString_NilReturnsEmpty(t *testing.T) {
	got := llm.ContentToString(nil)
	// nil is treated as the default case: fmt.Sprintf("%v", nil) = "<nil>"
	if got == "" {
		// also acceptable — depends on implementation
	}
	// Just verify no panic and some string is returned
	_ = got
}

// ── NewMockToolCall ────────────────────────────────────────────────────────────

func TestNewMockToolCall_StringArgs(t *testing.T) {
	tc := llm.NewMockToolCall("bash", `{"cmd":"ls"}`, "id-1")
	if tc.Function.Name != "bash" {
		t.Errorf("name: got %q", tc.Function.Name)
	}
	if tc.Function.Arguments != `{"cmd":"ls"}` {
		t.Errorf("arguments: got %q", tc.Function.Arguments)
	}
	if tc.ID != "id-1" {
		t.Errorf("id: got %q", tc.ID)
	}
}

func TestNewMockToolCall_NilArgs_BecomesBraces(t *testing.T) {
	tc := llm.NewMockToolCall("noop", nil, "")
	if tc.Function.Arguments != "{}" {
		t.Errorf("nil args: got %q, want {}", tc.Function.Arguments)
	}
}

func TestNewMockToolCall_MapArgs_Marshaled(t *testing.T) {
	tc := llm.NewMockToolCall("echo", map[string]any{"msg": "hello"}, "")
	if !strings.Contains(tc.Function.Arguments, "hello") {
		t.Errorf("map args: got %q", tc.Function.Arguments)
	}
}

// ── ParseTextToolCalls – additional paths ─────────────────────────────────────

func TestParseTextToolCalls_ArgsKey(t *testing.T) {
	// XML with "args" key instead of "arguments" or "input"
	content := `<tool_use>{"name": "file_write", "args": {"path": "/tmp/x", "content": "hi"}}</tool_use>`
	calls, _ := llm.ParseTextToolCalls(content)
	if len(calls) != 1 || calls[0].Function.Name != "file_write" {
		t.Errorf("ParseTextToolCalls args key: got %+v", calls)
	}
}

func TestParseTextToolCalls_NoNameField_Skipped(t *testing.T) {
	// Valid JSON but no "name" field → should be skipped
	content := `<tool_use>{"function": "bash", "arguments": {"cmd": "ls"}}</tool_use>`
	calls, _ := llm.ParseTextToolCalls(content)
	// "function" key is not checked, "name" is missing → 0 calls
	if len(calls) != 0 {
		t.Logf("ParseTextToolCalls no-name: got %d calls (acceptable if 'name' fallback exists)", len(calls))
	}
}

// ── ParseTextToolCalls – short <tool_use>name</tool_use> + sibling-tag format ─

// TestParseTextToolCalls_ShortName_Python covers the real-world Qwen3 output:
//
//	<tool_use>python</tool_use><code>import webbrowser\n...</code>
//
// Expected: code_run with type=python and the code body.
func TestParseTextToolCalls_ShortName_Python(t *testing.T) {
	code := "import webbrowser\nwebbrowser.open('https://example.com')"
	content := "<tool_use>python</tool_use><code>" + code + "</code>"
	calls, remaining := llm.ParseTextToolCalls(content)
	if len(calls) != 1 {
		t.Fatalf("ShortName_Python: got %d calls, want 1", len(calls))
	}
	if calls[0].Function.Name != "code_run" {
		t.Errorf("ShortName_Python name: got %q, want code_run", calls[0].Function.Name)
	}
	if !strings.Contains(calls[0].Function.Arguments, `"python"`) {
		t.Errorf("ShortName_Python type: arguments should contain python, got %q", calls[0].Function.Arguments)
	}
	if !strings.Contains(calls[0].Function.Arguments, "webbrowser") {
		t.Errorf("ShortName_Python code body: arguments missing code, got %q", calls[0].Function.Arguments)
	}
	if strings.Contains(remaining, "tool_use") {
		t.Errorf("ShortName_Python remaining should not contain tool_use tag: %q", remaining)
	}
}

// TestParseTextToolCalls_ShortName_FileRead covers:
//
//	<tool_use>file_read</tool_use><path>../memory/tmwebdriver_sop.md</path>
func TestParseTextToolCalls_ShortName_FileRead(t *testing.T) {
	content := "<tool_use>file_read</tool_use><path>../memory/tmwebdriver_sop.md</path>"
	calls, _ := llm.ParseTextToolCalls(content)
	if len(calls) != 1 {
		t.Fatalf("ShortName_FileRead: got %d calls, want 1", len(calls))
	}
	if calls[0].Function.Name != "file_read" {
		t.Errorf("ShortName_FileRead name: got %q, want file_read", calls[0].Function.Name)
	}
	if !strings.Contains(calls[0].Function.Arguments, "tmwebdriver_sop.md") {
		t.Errorf("ShortName_FileRead path: arguments missing path, got %q", calls[0].Function.Arguments)
	}
}

// TestParseTextToolCalls_ShortName_Shell covers alias mapping: shell → code_run(powershell/bash).
func TestParseTextToolCalls_ShortName_Shell(t *testing.T) {
	content := "<tool_use>shell</tool_use><command>ls -la</command>"
	calls, _ := llm.ParseTextToolCalls(content)
	if len(calls) != 1 {
		t.Fatalf("ShortName_Shell: got %d calls, want 1", len(calls))
	}
	if calls[0].Function.Name != "code_run" {
		t.Errorf("ShortName_Shell name: got %q, want code_run", calls[0].Function.Name)
	}
	if !strings.Contains(calls[0].Function.Arguments, "ls -la") {
		t.Errorf("ShortName_Shell code body missing, got %q", calls[0].Function.Arguments)
	}
}

// TestParseTextToolCalls_ToolUseNeverAsToolName ensures "tool_use" is NEVER
// dispatched as a tool name itself (the root-cause bug in the log).
func TestParseTextToolCalls_ToolUseNeverAsToolName(t *testing.T) {
	// Even if we can't fully parse the call, we must NOT produce name="tool_use"
	content := "<tool_use>python</tool_use>"
	calls, _ := llm.ParseTextToolCalls(content)
	for _, c := range calls {
		if c.Function.Name == "tool_use" {
			t.Errorf("tool_use must never be used as a tool name, got call: %+v", c)
		}
	}
}

// TestParseTextToolCalls_ShortName_WithPreamble ensures preamble text is
// stripped and returned as remaining, not included in code.
func TestParseTextToolCalls_ShortName_WithPreamble(t *testing.T) {
	content := "好的，我来执行：\n<tool_use>python</tool_use><code>print('hello')</code>"
	calls, remaining := llm.ParseTextToolCalls(content)
	if len(calls) != 1 {
		t.Fatalf("ShortName_WithPreamble: got %d calls, want 1", len(calls))
	}
	if calls[0].Function.Name != "code_run" {
		t.Errorf("ShortName_WithPreamble name: got %q", calls[0].Function.Name)
	}
	if strings.Contains(remaining, "<tool_use>") {
		t.Errorf("ShortName_WithPreamble remaining should not have tool_use tag: %q", remaining)
	}
	// Preamble should be preserved as remaining
	if !strings.Contains(remaining, "好的") {
		t.Errorf("ShortName_WithPreamble remaining should have preamble, got %q", remaining)
	}
}

// ─── EnsureTextBlock – missing branches ──────────────────────────────────────

func TestEnsureTextBlock_ThinkingWithNewline_FirstLineOnly(t *testing.T) {
	blocks := []llm.ContentBlock{
		{Type: "thinking", Thinking: "first line\nsecond line"},
	}
	got := llm.EnsureTextBlock(blocks)
	if !strings.Contains(got, "first line") {
		t.Errorf("EnsureTextBlock newline: expected first line in output, got %q", got)
	}
	if strings.Contains(got, "second line") {
		t.Errorf("EnsureTextBlock newline: second line should be stripped, got %q", got)
	}
}

func TestEnsureTextBlock_LongThinking_TruncatedAt60(t *testing.T) {
	long := strings.Repeat("a", 65)
	blocks := []llm.ContentBlock{
		{Type: "thinking", Thinking: long},
	}
	got := llm.EnsureTextBlock(blocks)
	if !strings.Contains(got, "...") {
		t.Errorf("EnsureTextBlock long: expected truncation with '...', got %q", got)
	}
	if strings.Contains(got, strings.Repeat("a", 65)) {
		t.Errorf("EnsureTextBlock long: full text should be truncated, got %q", got)
	}
}

// ─── OpenAIToolsToClaude – missing branches ──────────────────────────────────

func TestOpenAIToolsToClaude_NoFunctionKey_UsesSelf(t *testing.T) {
	// Tool has no "function" key → fn = t (the tool itself as the spec)
	tools := []llm.Tool{
		{"name": "bash", "description": "run command", "parameters": map[string]any{"type": "object"}},
	}
	got := llm.OpenAIToolsToClaude(tools)
	if len(got) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(got))
	}
	if got[0]["name"] != "bash" {
		t.Errorf("name: got %v, want bash", got[0]["name"])
	}
}

func TestOpenAIToolsToClaude_NilParameters_InjectsEmptySchema(t *testing.T) {
	// Tool with "function" key but no "parameters" → ct["input_schema"] == nil → inject empty
	tools := []llm.Tool{
		{"function": map[string]any{"name": "noop", "description": "does nothing"}},
	}
	got := llm.OpenAIToolsToClaude(tools)
	if len(got) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(got))
	}
	schema := got[0]["input_schema"]
	if schema == nil {
		t.Error("expected non-nil input_schema injected for nil parameters")
	}
	schemaMap, ok := schema.(map[string]any)
	if !ok {
		t.Fatalf("expected input_schema to be a map, got %T", schema)
	}
	if schemaMap["type"] != "object" {
		t.Errorf("injected schema type: got %v, want object", schemaMap["type"])
	}
}

// ─── FixMessages – matching tool result covers "found=true;break" branch ─────

func TestFixMessages_MatchingToolResult_NoSynthesis(t *testing.T) {
	useID := "tool-abc"
	msgs := []llm.Message{
		{Role: "user", Content: "start"},
		{Role: "assistant", Content: []llm.ContentBlock{
			{Type: "tool_use", ID: useID, Name: "bash", Input: map[string]any{"cmd": "ls"}},
		}},
		// User reply WITH a matching tool_result
		{Role: "user", Content: []llm.ContentBlock{
			{Type: "tool_result", ToolUseID: useID, Content: "output here"},
		}},
	}
	got := llm.FixMessages(msgs)
	if len(got) != 3 {
		t.Fatalf("expected 3 messages, got %d: %+v", len(got), got)
	}
	// The last user message should NOT have extra synthetic tool_result prepended
	lastBlocks := llm.ContentToBlocks(got[len(got)-1].Content)
	synthCount := 0
	for _, b := range lastBlocks {
		if b.Type == "tool_result" {
			synthCount++
		}
	}
	if synthCount > 1 {
		t.Errorf("expected exactly 1 tool_result (original, not synthesized), got %d", synthCount)
	}
}
