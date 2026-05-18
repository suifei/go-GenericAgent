package llm_test

import (
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// ── helpers ───────────────────────────────────────────────────────────────────

// sseStream converts a slice of SSE data lines into an io.Reader.
// Each element becomes "data: <line>\n\n".
func sseStream(lines ...string) *strings.Reader {
	var sb strings.Builder
	for _, l := range lines {
		sb.WriteString("data: ")
		sb.WriteString(l)
		sb.WriteString("\n\n")
	}
	return strings.NewReader(sb.String())
}

// drainAndClose reads from the (already closed or fully sent) channel.
// For SSE tests, ParseClaudeSSE/ParseOpenAISSE block until the stream is
// exhausted, so the channel will have all tokens once the function returns.
func collectTokens(out chan string) []string {
	close(out)
	var toks []string
	for t := range out {
		toks = append(toks, t)
	}
	return toks
}

// ── ParseClaudeSSE ───────────────────────────────────────────────────────────

func TestParseClaudeSSE_TextBlock(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"type":"message_start","message":{"usage":{"input_tokens":5,"output_tokens":0,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" world"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
		`{"type":"message_stop"}`,
	)
	blocks, err := llm.ParseClaudeSSE(r, out)
	if err != nil {
		t.Fatalf("ParseClaudeSSE text: err=%v", err)
	}
	toks := collectTokens(out)

	joined := strings.Join(toks, "")
	if joined != "Hello world" {
		t.Errorf("ParseClaudeSSE tokens: got %q, want %q", joined, "Hello world")
	}
	if len(blocks) != 1 || blocks[0].Type != "text" {
		t.Fatalf("ParseClaudeSSE blocks: got %+v", blocks)
	}
	if blocks[0].Text != "Hello world" {
		t.Errorf("ParseClaudeSSE block text: got %q", blocks[0].Text)
	}
}

func TestParseClaudeSSE_ThinkingBlock(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"my plan"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-abc"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"answer"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
		`{"type":"message_stop"}`,
	)
	blocks, err := llm.ParseClaudeSSE(r, out)
	if err != nil {
		t.Fatalf("ParseClaudeSSE thinking: err=%v", err)
	}
	collectTokens(out)

	if len(blocks) != 2 {
		t.Fatalf("ParseClaudeSSE thinking: got %d blocks, want 2", len(blocks))
	}
	think := blocks[0]
	if think.Type != "thinking" || think.Thinking != "my plan" || think.Signature != "sig-abc" {
		t.Errorf("ParseClaudeSSE thinking block: got %+v", think)
	}
	text := blocks[1]
	if text.Type != "text" || text.Text != "answer" {
		t.Errorf("ParseClaudeSSE text block: got %+v", text)
	}
}

func TestParseClaudeSSE_ToolUseBlock(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tu-1","name":"bash"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"cmd\":"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"\"ls\"}"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`,
		`{"type":"message_stop"}`,
	)
	blocks, err := llm.ParseClaudeSSE(r, out)
	if err != nil {
		t.Fatalf("ParseClaudeSSE tool_use: err=%v", err)
	}
	collectTokens(out)

	if len(blocks) != 1 || blocks[0].Type != "tool_use" {
		t.Fatalf("ParseClaudeSSE tool_use block: got %+v", blocks)
	}
	b := blocks[0]
	if b.ID != "tu-1" || b.Name != "bash" {
		t.Errorf("ParseClaudeSSE tool_use id/name: got id=%q name=%q", b.ID, b.Name)
	}
	if cmd, _ := b.Input["cmd"].(string); cmd != "ls" {
		t.Errorf("ParseClaudeSSE tool_use input cmd: got %v", b.Input)
	}
}

func TestParseClaudeSSE_MalformedLineSkipped(t *testing.T) {
	out := make(chan string, 64)
	// inject a non-JSON line between valid events
	var sb strings.Builder
	sb.WriteString("data: not-json-at-all\n\n")
	sb.WriteString(`data: {"type":"content_block_start","index":0,"content_block":{"type":"text"}}` + "\n\n")
	sb.WriteString(`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}` + "\n\n")
	sb.WriteString(`data: {"type":"content_block_stop","index":0}` + "\n\n")
	sb.WriteString(`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}` + "\n\n")
	sb.WriteString(`data: {"type":"message_stop"}` + "\n\n")

	blocks, err := llm.ParseClaudeSSE(strings.NewReader(sb.String()), out)
	if err != nil {
		t.Fatalf("ParseClaudeSSE malformed: err=%v", err)
	}
	collectTokens(out)
	if len(blocks) == 0 || blocks[0].Type != "text" || blocks[0].Text != "ok" {
		t.Errorf("ParseClaudeSSE malformed skip: got %+v", blocks)
	}
}

func TestParseClaudeSSE_EmptyStream(t *testing.T) {
	out := make(chan string, 64)
	// Empty stream: no message_stop, should get warning block
	blocks, err := llm.ParseClaudeSSE(strings.NewReader(""), out)
	if err != nil {
		t.Fatalf("ParseClaudeSSE empty: err=%v", err)
	}
	collectTokens(out)
	// Should append a warning block
	if len(blocks) == 0 {
		t.Error("ParseClaudeSSE empty: expected warning block, got none")
	}
	last := blocks[len(blocks)-1]
	if last.Type != "text" || !strings.Contains(last.Text, "!!!") {
		t.Errorf("ParseClaudeSSE empty: expected warning text, got %+v", last)
	}
}

// ── ParseOpenAISSE — chat_completions mode ────────────────────────────────────

func TestParseOpenAISSE_ChatText(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"id":"cmp-1","choices":[{"index":0,"delta":{"content":"Hi"},"finish_reason":null}]}`,
		`{"id":"cmp-1","choices":[{"index":0,"delta":{"content":" there"},"finish_reason":null}]}`,
		`{"id":"cmp-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`[DONE]`,
	)
	blocks, err := llm.ParseOpenAISSE(r, "chat_completions", out)
	if err != nil {
		t.Fatalf("ParseOpenAISSE chat text: err=%v", err)
	}
	toks := collectTokens(out)
	joined := strings.Join(toks, "")
	if joined != "Hi there" {
		t.Errorf("ParseOpenAISSE chat tokens: got %q, want %q", joined, "Hi there")
	}
	if len(blocks) != 1 || blocks[0].Type != "text" || blocks[0].Text != "Hi there" {
		t.Errorf("ParseOpenAISSE chat blocks: got %+v", blocks)
	}
}

func TestParseOpenAISSE_ChatToolCall(t *testing.T) {
	out := make(chan string, 64)
	// Single SSE event with complete arguments (avoids multi-chunk JSON escaping issues)
	r := sseStream(
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call-1","function":{"name":"bash","arguments":"{\"cmd\":\"ls\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`[DONE]`,
	)
	blocks, err := llm.ParseOpenAISSE(r, "chat_completions", out)
	if err != nil {
		t.Fatalf("ParseOpenAISSE chat tool: err=%v", err)
	}
	collectTokens(out)
	var toolBlocks []llm.ContentBlock
	for _, b := range blocks {
		if b.Type == "tool_use" {
			toolBlocks = append(toolBlocks, b)
		}
	}
	if len(toolBlocks) != 1 {
		t.Fatalf("ParseOpenAISSE chat tool: got %d tool_use blocks: %+v", len(toolBlocks), blocks)
	}
	tb := toolBlocks[0]
	if tb.Name != "bash" || tb.ID != "call-1" {
		t.Errorf("ParseOpenAISSE chat tool name/id: got name=%q id=%q", tb.Name, tb.ID)
	}
	if cmd, _ := tb.Input["cmd"].(string); cmd != "ls" {
		t.Errorf("ParseOpenAISSE chat tool input: got %v", tb.Input)
	}
}
func TestParseOpenAISSE_ChatReasoningContent(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"choices":[{"index":0,"delta":{"reasoning_content":"thinking...","content":""}}]}`,
		`{"choices":[{"index":0,"delta":{"content":"final"}}]}`,
		`[DONE]`,
	)
	blocks, err := llm.ParseOpenAISSE(r, "chat_completions", out)
	if err != nil {
		t.Fatalf("ParseOpenAISSE chat reasoning: err=%v", err)
	}
	collectTokens(out)
	hasThinking := false
	for _, b := range blocks {
		if b.Type == "thinking" && b.Thinking == "thinking..." {
			hasThinking = true
		}
	}
	if !hasThinking {
		t.Errorf("ParseOpenAISSE reasoning: missing thinking block; got %+v", blocks)
	}
}

func TestParseOpenAISSE_ChatDoneTerminates(t *testing.T) {
	out := make(chan string, 64)
	// [DONE] must terminate parsing even with more lines after
	r := sseStream(
		`{"choices":[{"index":0,"delta":{"content":"first"}}]}`,
		`[DONE]`,
		`{"choices":[{"index":0,"delta":{"content":"should not appear"}}]}`,
	)
	blocks, err := llm.ParseOpenAISSE(r, "chat_completions", out)
	if err != nil {
		t.Fatalf("ParseOpenAISSE [DONE]: err=%v", err)
	}
	collectTokens(out)
	for _, b := range blocks {
		if strings.Contains(b.Text, "should not appear") {
			t.Errorf("ParseOpenAISSE [DONE]: content after DONE appeared in blocks: %+v", b)
		}
	}
}

// ── ParseOpenAISSE — responses API mode ───────────────────────────────────────

func TestParseOpenAISSE_ResponsesText(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"type":"response.output_text.delta","delta":"Hello"}`,
		`{"type":"response.output_text.delta","delta":" from responses"}`,
		`{"type":"response.completed","response":{"usage":{}}}`,
		`[DONE]`,
	)
	blocks, err := llm.ParseOpenAISSE(r, "responses", out)
	if err != nil {
		t.Fatalf("ParseOpenAISSE responses text: err=%v", err)
	}
	toks := collectTokens(out)
	joined := strings.Join(toks, "")
	if joined != "Hello from responses" {
		t.Errorf("ParseOpenAISSE responses tokens: got %q", joined)
	}
	if len(blocks) != 1 || blocks[0].Text != "Hello from responses" {
		t.Errorf("ParseOpenAISSE responses blocks: got %+v", blocks)
	}
}

func TestParseOpenAISSE_ResponsesFunctionCall(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","call_id":"fc-1","name":"bash"}}`,
		`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"cmd\":\"pwd\"}"}`,
		`{"type":"response.function_call_arguments.done","output_index":0,"arguments":"{\"cmd\":\"pwd\"}"}`,
		`[DONE]`,
	)
	blocks, err := llm.ParseOpenAISSE(r, "responses", out)
	if err != nil {
		t.Fatalf("ParseOpenAISSE responses func: err=%v", err)
	}
	collectTokens(out)
	var toolBlocks []llm.ContentBlock
	for _, b := range blocks {
		if b.Type == "tool_use" {
			toolBlocks = append(toolBlocks, b)
		}
	}
	if len(toolBlocks) != 1 {
		t.Fatalf("ParseOpenAISSE responses func: got %d tool blocks: %+v", len(toolBlocks), blocks)
	}
	tb := toolBlocks[0]
	if tb.Name != "bash" || tb.ID != "fc-1" {
		t.Errorf("ParseOpenAISSE responses func name/id: name=%q id=%q", tb.Name, tb.ID)
	}
}

// ── ParseClaudeSSE extra branches ─────────────────────────────────────────────

func TestParseClaudeSSE_ErrorEvent_AppendsWarnBlock(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(`{"type":"error","error":{"message":"rate_limit_exceeded"}}`)
	blocks, err := llm.ParseClaudeSSE(r, out)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	collectTokens(out)
	var foundWarn bool
	for _, b := range blocks {
		if strings.Contains(b.Text, "!!!") {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Errorf("expected warn block from error event, blocks=%+v", blocks)
	}
}

func TestParseClaudeSSE_MaxTokensStop_WarnBlock(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"type":"content_block_start","index":0,"content_block":{"type":"text"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"cut off"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`,
		`{"type":"message_stop"}`,
	)
	blocks, err := llm.ParseClaudeSSE(r, out)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	collectTokens(out)
	var foundTrunc bool
	for _, b := range blocks {
		if strings.Contains(b.Text, "max_tokens") || strings.Contains(b.Text, "truncated") || strings.Contains(b.Text, "Truncated") {
			foundTrunc = true
		}
	}
	if !foundTrunc {
		t.Errorf("expected max_tokens warning block, got %+v", blocks)
	}
}

func TestParseClaudeSSE_UnclosedToolBlock_Finalized(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tu-1","name":"bash"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"cmd\":\"ls\"}"}}`,
		// no content_block_stop — finalize path
		`{"type":"message_stop"}`,
	)
	blocks, err := llm.ParseClaudeSSE(r, out)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	collectTokens(out)
	// The open block should be finalized and appended
	if len(blocks) == 0 {
		t.Error("expected finalized tool_use block from unclosed stream")
	}
}

func TestParseClaudeSSE_ToolUse_InvalidJSON_RawFallback(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tu-1","name":"bash"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"not-valid-json"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`,
		`{"type":"message_stop"}`,
	)
	blocks, err := llm.ParseClaudeSSE(r, out)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	collectTokens(out)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(blocks))
	}
	if _, ok := blocks[0].Input["_raw"]; !ok {
		t.Errorf("expected _raw key for invalid JSON input, got %+v", blocks[0].Input)
	}
}

func TestParseClaudeSSE_UnclosedTextBlock_Finalized(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"type":"content_block_start","index":0,"content_block":{"type":"text"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}`,
		// stream ends with no content_block_stop
		`{"type":"message_stop"}`,
	)
	blocks, err := llm.ParseClaudeSSE(r, out)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	collectTokens(out)
	var hasText bool
	for _, b := range blocks {
		if b.Type == "text" && b.Text == "partial" {
			hasText = true
		}
	}
	if !hasText {
		t.Errorf("expected finalized text block, got %+v", blocks)
	}
}

// ── ParseOpenAISSE: usage event without choices → recordUsage chat_completions ─

func TestParseOpenAISSE_Chat_UsageEventNoChoices(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		`{"choices":[{"index":0,"delta":{"content":"hi"}}]}`,
		`{"usage":{"prompt_tokens":10,"prompt_tokens_details":{"cached_tokens":2},"completion_tokens":5}}`,
		`[DONE]`,
	)
	blocks, err := llm.ParseOpenAISSE(r, "chat_completions", out)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	collectTokens(out)
	if len(blocks) == 0 {
		t.Error("expected at least one block")
	}
}

// ── ParseOpenAISSE responses: output_text.done path when seenDelta is false ───

func TestParseOpenAISSE_Responses_TextDone_NoDeltas(t *testing.T) {
	out := make(chan string, 64)
	r := sseStream(
		// no output_text.delta — only the "done" event carries text
		`{"type":"response.output_text.done","text":"full response text"}`,
		`[DONE]`,
	)
	blocks, err := llm.ParseOpenAISSE(r, "responses", out)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	toks := collectTokens(out)
	joined := strings.Join(toks, "")
	if joined != "full response text" {
		t.Errorf("responses text.done: got %q", joined)
	}
	if len(blocks) != 1 || blocks[0].Text != "full response text" {
		t.Errorf("responses text.done blocks: %+v", blocks)
	}
}
