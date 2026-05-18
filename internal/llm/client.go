package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ─────────────────────────────────────────────────────────────────────────────
// LLMClient interface
// ─────────────────────────────────────────────────────────────────────────────

// LLMClient is the unified interface for ToolClient and NativeToolClient.
// Mirrors llmcore.py top-level public contract used by agent_loop.
type LLMClient interface {
	// Chat sends messages+tools, streams tokens to out, returns the final response.
	// messages is OpenAI-format: [{"role":"system/user/assistant","content":...,"tool_results":[...]}]
	Chat(ctx context.Context, messages []map[string]any, tools []Tool, out chan<- string) (*MockResponse, error)
	GetName() string
	GetLastTools() string
	SetLastTools(string)
	GetBackendHistory() []Message
	SetBackendHistory([]Message)
	GetLogPath() string
	SetLogPath(string)
	// SetBackendAttr sets a named attribute on the underlying session at runtime.
	// Mirrors Python's setattr(self.llmclient.backend, key, value).
	SetBackendAttr(key, value string)
}

// ─────────────────────────────────────────────────────────────────────────────
// ToolClient  — text-protocol wrapper
// ─────────────────────────────────────────────────────────────────────────────

// ToolClient wraps a text-protocol session (ClaudeSession, OAISession, or MixinSession).
// It encodes messages+tools into a flat text prompt, calls backend.AskText,
// then parses tool calls from the raw text response.
// Mirrors llmcore.py::ToolClient.
type ToolClient struct {
	backend       SessionIface
	lastTools     string
	totalCDTokens int
	logPath       string
	mu            sync.Mutex
}

// NewToolClient creates a ToolClient wrapping the given text session.
func NewToolClient(backend SessionIface) *ToolClient {
	return &ToolClient{backend: backend}
}

func (c *ToolClient) GetName() string                  { return c.backend.GetName() }
func (c *ToolClient) GetLastTools() string             { c.mu.Lock(); defer c.mu.Unlock(); return c.lastTools }
func (c *ToolClient) SetLastTools(s string)            { c.mu.Lock(); c.lastTools = s; c.mu.Unlock() }
func (c *ToolClient) GetBackendHistory() []Message     { return c.backend.GetHistory() }
func (c *ToolClient) SetBackendHistory(h []Message)    { c.backend.SetHistory(h) }
func (c *ToolClient) GetLogPath() string               { return c.logPath }
func (c *ToolClient) SetLogPath(p string)              { c.logPath = p }
func (c *ToolClient) SetBackendAttr(key, value string) { c.backend.SetAttr(key, value) }

func (c *ToolClient) GetBackendSession() SessionIface { return c.backend }

// Chat encodes messages+tools to a protocol prompt, streams response, returns parsed result.
// Mirrors llmcore.py::ToolClient.chat.
func (c *ToolClient) Chat(ctx context.Context, messages []map[string]any, tools []Tool, out chan<- string) (*MockResponse, error) {
	// Deep copy tools so we don't mutate the caller's slice
	toolsCopy := deepCopyTools(tools)
	// Hack file_write: remove content property, append protocol note to description
	for _, t := range toolsCopy {
		fn, _ := t["function"].(map[string]any)
		if fn == nil {
			continue
		}
		if fn["name"] == "file_write" {
			if params, ok := fn["parameters"].(map[string]any); ok {
				if props, ok := params["properties"].(map[string]any); ok {
					delete(props, "content")
				}
			}
			extra := ". Content must be placed in <file_content> tags in reply body, not in args"
			desc, _ := fn["description"].(string)
			if !strings.Contains(desc, extra) {
				fn["description"] = desc + extra
			}
			break
		}
	}

	fullPrompt := c.buildProtocolPrompt(messages, toolsCopy)
	fmt.Printf("Full prompt length: %d chars\n", len(fullPrompt))
	writeLLMLog("Prompt", fullPrompt, c.logPath)

	var rawText strings.Builder
	tmpCh := make(chan string, 512)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for chunk := range tmpCh {
			rawText.WriteString(chunk)
			out <- chunk
		}
	}()
	err := c.backend.AskText(ctx, fullPrompt, tmpCh)
	close(tmpCh)
	wg.Wait()
	if err != nil {
		return nil, err
	}

	raw := rawText.String()
	writeLLMLog("Response", raw, c.logPath)
	return c.parseMixedResponse(raw), nil
}

// buildProtocolPrompt builds the full text prompt from messages and tools.
// Mirrors llmcore.py::ToolClient._build_protocol_prompt.
func (c *ToolClient) buildProtocolPrompt(messages []map[string]any, tools []Tool) string {
	var systemContent string
	var historyMsgs []map[string]any
	for _, m := range messages {
		role, _ := m["role"].(string)
		if strings.EqualFold(role, "system") {
			systemContent, _ = m["content"].(string)
		} else {
			historyMsgs = append(historyMsgs, m)
		}
	}
	toolInstruction := c.prepareToolInstruction(tools)
	var sb strings.Builder
	if systemContent != "" {
		sb.WriteString(systemContent)
		sb.WriteByte('\n')
	}
	sb.WriteString(toolInstruction)
	c.mu.Lock()
	for _, m := range historyMsgs {
		role, _ := m["role"].(string)
		roleLabel := "USER"
		if strings.EqualFold(role, "assistant") {
			roleLabel = "ASSISTANT"
		}
		sb.WriteString("=== " + roleLabel + " ===\n")
		if trs, ok := m["tool_results"].([]any); ok {
			for _, tr := range trs {
				trMap, _ := tr.(map[string]any)
				if trMap == nil {
					continue
				}
				content, _ := trMap["content"].(string)
				sb.WriteString("<tool_result>" + content + "</tool_result>\n")
			}
		}
		content, _ := m["content"].(string)
		sb.WriteString(content + "\n")
		c.totalCDTokens += len(content) / 3
	}
	if c.totalCDTokens > 9000 {
		c.lastTools = ""
	}
	c.mu.Unlock()
	sb.WriteString("=== ASSISTANT ===\n")
	return sb.String()
}

// prepareToolInstruction returns the tool instruction section.
// If tools unchanged, returns short "still active" line.
// Mirrors llmcore.py::ToolClient._prepare_tool_instruction.
func (c *ToolClient) prepareToolInstruction(tools []Tool) string {
	if len(tools) == 0 {
		return ""
	}
	toolsJSON, _ := json.Marshal(tools)
	toolsStr := string(toolsJSON)
	isEN := os.Getenv("GA_LANG") == "en"

	c.mu.Lock()
	lastTools := c.lastTools
	c.mu.Unlock()

	if lastTools == toolsStr {
		if isEN {
			return "\n### Tools: still active, **ready to call**. Protocol unchanged.\n"
		}
		return "\n### 工具库状态：持续有效（code_run/file_read等），**可正常调用**。调用协议沿用。\n"
	}

	c.mu.Lock()
	c.lastTools = toolsStr
	c.totalCDTokens = 0
	c.mu.Unlock()

	var header string
	if isEN {
		header = `
### Interaction Protocol (must follow strictly, always in effect)
Follow these steps to think and act:
1. **Think**: Analyze the current situation and strategy inside ` + "`<thinking>`" + ` tags.
2. **Summarize**: Output a minimal one-line (<30 words) physical snapshot in ` + "`<summary>`" + `: new info from last tool result + current tool call intent. This goes into long-term working memory. Must contain real information, no filler.
3. **Act**: If you need to call tools, output one or more **<tool_use> blocks** after your reply, then stop.
`
	} else {
		header = `
### 交互协议 (必须严格遵守，持续有效)
请按照以下步骤思考并行动：
1. **思考**: 在 ` + "`<thinking>`" + ` 标签中先进行思考，分析现状和策略。
2. **总结**: 在 ` + "`<summary>`" + ` 中输出*极为简短*的高度概括的单行（<30字）物理快照，包括上次工具调用结果产生的新信息+本次工具调用意图。此内容将进入长期工作记忆，记录关键信息，严禁输出无实际信息增量的描述。
3. **行动**: 如需调用工具，请在回复正文之后输出一个（或多个）**<tool_use>块**，然后结束。
`
	}
	return header + "Format: ```<tool_use>{\"name\": \"tool_name\", \"arguments\": {...}}</tool_use>```\n\n" +
		"### Tools (mounted, always in effect):\n" + toolsStr + "\n"
}

// parseMixedResponse extracts thinking, text, and tool calls from raw response text.
// Mirrors llmcore.py::ToolClient._parse_mixed_response.
func (c *ToolClient) parseMixedResponse(text string) *MockResponse {
	remaining := text
	var thinking string
	thinkRe := regexp.MustCompile(`(?s)<think(?:ing)?>(.*?)</think(?:ing)?>`)
	if m := thinkRe.FindStringSubmatch(text); m != nil {
		thinking = strings.TrimSpace(m[1])
		remaining = thinkRe.ReplaceAllString(remaining, "")
	}
	toolCalls, remaining := ParseTextToolCalls(remaining)
	if len(toolCalls) == 0 {
		// Try weak XML fallback: <tool_use>...
		if strings.Contains(remaining, "<tool_use>") {
			parts := strings.SplitN(remaining, "<tool_use>", 2)
			weaktoolstr := strings.TrimSpace(parts[1])
			weaktoolstr = strings.TrimLeft(weaktoolstr, "><")
			var jsonStr string
			if strings.HasSuffix(weaktoolstr, "}") {
				jsonStr = weaktoolstr
			} else if strings.Contains(weaktoolstr, "```") {
				p := strings.Split(weaktoolstr, "```")
				if strings.TrimSpace(p[0]) != "" && strings.HasSuffix(strings.TrimSpace(p[0]), "}") {
					jsonStr = strings.TrimSpace(p[0])
				}
			}
			if jsonStr != "" {
				if d, err := TryParse(jsonStr); err == nil {
					name, _ := d["name"].(string)
					if name == "" {
						name, _ = d["function"].(string)
					}
					if name == "" {
						name, _ = d["tool"].(string)
					}
					if name != "" {
						args := firstMap(d["arguments"], d["args"], d["input"])
						if args == nil {
							args = d
						}
						toolCalls = append(toolCalls, NewMockToolCall(name, args, ""))
						remaining = parts[0]
					}
				}
			} else {
				remaining = parts[0]
			}
		} else if strings.Contains(remaining, `"name":`) && strings.Contains(remaining, `"arguments":`) {
			// Bare JSON fallback
			jsonRe := regexp.MustCompile(`(?s)\{.*"name":.*\}`)
			if m := jsonRe.FindString(remaining); m != "" {
				if d, err := TryParse(strings.TrimSpace(m)); err == nil {
					name, _ := d["name"].(string)
					if name != "" {
						args := firstMap(d["arguments"], d["args"], d["input"])
						if args == nil {
							args = d
						}
						toolCalls = append(toolCalls, NewMockToolCall(name, args, ""))
						remaining = strings.ReplaceAll(remaining, m, "")
					}
				}
			}
		}
	}
	if len(toolCalls) == 0 {
		c.mu.Lock()
		// If we failed to parse any tool calls, reset last_tools to force full instruction next time
		c.mu.Unlock()
	}
	return &MockResponse{
		Thinking:  thinking,
		Content:   strings.TrimSpace(remaining),
		ToolCalls: toolCalls,
		Raw:       text,
	}
}

// firstMap returns the first non-nil map[string]any from the candidates.
func firstMap(candidates ...any) map[string]any {
	for _, c := range candidates {
		if m, ok := c.(map[string]any); ok && m != nil {
			return m
		}
	}
	return nil
}

// ─────────────────────────────────────────────────────────────────────────────
// NativeToolClient  — native function-calling wrapper
// ─────────────────────────────────────────────────────────────────────────────

const thinkingPromptZH = `### 行动规范（持续有效）
每次回复（含工具调用轮）都先在回复文字中包含一个<summary></summary> 中输出极简单行（<30字）物理快照：上次结果新信息+本次意图。此内容进入长期工作记忆。

**若用户需求未完成，必须进行工具调用！**`

const thinkingPromptEN = `### Action Protocol (always in effect)
The reply body should first include a minimal one-line (<30 words) physical snapshot in <summary></summary>: new info from last result + current intent. This goes into long-term working memory.

**If the user's request is not yet complete, tool calls are required!**`

func thinkingPrompt() string {
	if os.Getenv("GA_LANG") == "en" {
		return thinkingPromptEN
	}
	return thinkingPromptZH
}

// NativeToolClient wraps a native session (NativeClaudeSession, NativeOAISession, or MixinSession[native]).
// It passes messages as structured content blocks.
// Mirrors llmcore.py::NativeToolClient.
type NativeToolClient struct {
	backend        SessionIface
	pendingToolIDs []string
	logPath        string
	lastTools      string
	currentSystem  string
	mu             sync.Mutex
}

// NewNativeToolClient creates a NativeToolClient.
func NewNativeToolClient(backend SessionIface) *NativeToolClient {
	ntc := &NativeToolClient{backend: backend}
	ntc.backend.SetSystem(thinkingPrompt())
	return ntc
}

func (c *NativeToolClient) GetName() string { return c.backend.GetName() }
func (c *NativeToolClient) GetLastTools() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastTools
}
func (c *NativeToolClient) SetLastTools(s string)            { c.mu.Lock(); c.lastTools = s; c.mu.Unlock() }
func (c *NativeToolClient) GetBackendHistory() []Message     { return c.backend.GetHistory() }
func (c *NativeToolClient) SetBackendHistory(h []Message)    { c.backend.SetHistory(h) }
func (c *NativeToolClient) GetLogPath() string               { return c.logPath }
func (c *NativeToolClient) SetLogPath(p string)              { c.logPath = p }
func (c *NativeToolClient) SetBackendAttr(key, value string) { c.backend.SetAttr(key, value) }

func (c *NativeToolClient) GetBackendSession() SessionIface { return c.backend }
func (c *NativeToolClient) setSystem(extraSystem string) {
	tp := thinkingPrompt()
	var combined string
	if extraSystem != "" {
		combined = extraSystem + "\n\n" + tp
	} else {
		combined = tp
	}
	c.mu.Lock()
	prev := c.currentSystem
	c.mu.Unlock()
	if combined != prev {
		fmt.Printf("[Debug] Updated system prompt, length %d chars.\n", len(combined))
		c.mu.Lock()
		c.currentSystem = combined
		c.mu.Unlock()
	}
	c.backend.SetSystem(combined)
}

// Chat sends messages with native function calling, streams tokens to out.
// Mirrors llmcore.py::NativeToolClient.chat.
func (c *NativeToolClient) Chat(ctx context.Context, messages []map[string]any, tools []Tool, out chan<- string) (*MockResponse, error) {
	if len(tools) > 0 {
		c.backend.SetTools(tools)
	}

	c.mu.Lock()
	histLen := len(c.backend.GetHistory())
	if histLen == 0 {
		c.pendingToolIDs = nil
	}
	c.mu.Unlock()

	var combinedContent []ContentBlock
	var toolResults []map[string]any

	for _, msg := range messages {
		role, _ := msg["role"].(string)
		content := msg["content"]

		if strings.EqualFold(role, "system") {
			sys, _ := content.(string)
			c.setSystem(sys)
			continue
		}

		// Accumulate content blocks
		switch v := content.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				combinedContent = append(combinedContent, ContentBlock{Type: "text", Text: v})
			}
		case []any:
			for _, item := range v {
				if m, ok := item.(map[string]any); ok {
					combinedContent = append(combinedContent, mapToContentBlock(m))
				}
			}
		case []ContentBlock:
			combinedContent = append(combinedContent, v...)
		case []map[string]any:
			for _, m := range v {
				combinedContent = append(combinedContent, mapToContentBlock(m))
			}
		}

		if strings.EqualFold(role, "user") {
			if trs, ok := msg["tool_results"].([]any); ok {
				for _, tr := range trs {
					if trMap, ok := tr.(map[string]any); ok {
						toolResults = append(toolResults, trMap)
					}
				}
			}
		}
	}

	// Build tool_result blocks, padding any orphaned pending tool IDs
	trIDSet := make(map[string]bool)
	var toolResultBlocks []ContentBlock
	for _, tr := range toolResults {
		toolUseID, _ := tr["tool_use_id"].(string)
		trContent, _ := tr["content"].(string)
		trIDSet[toolUseID] = true
		if toolUseID != "" {
			toolResultBlocks = append(toolResultBlocks, ContentBlock{
				Type:      "tool_result",
				ToolUseID: toolUseID,
				Content:   trContent,
			})
		} else {
			// No ID: prepend as text with <tool_result> wrapper
			combinedContent = append([]ContentBlock{
				{Type: "text", Text: "<tool_result>" + trContent + "</tool_result>"},
			}, combinedContent...)
		}
	}

	c.mu.Lock()
	for _, tid := range c.pendingToolIDs {
		if !trIDSet[tid] {
			toolResultBlocks = append(toolResultBlocks, ContentBlock{
				Type:      "tool_result",
				ToolUseID: tid,
				Content:   "",
			})
		}
	}
	c.pendingToolIDs = nil
	c.mu.Unlock()

	// Filter whitespace-only text blocks (cause 400 on strict API proxies)
	var filteredContent []ContentBlock
	for _, b := range combinedContent {
		if b.Type == "text" && strings.TrimSpace(b.Text) == "" {
			continue
		}
		filteredContent = append(filteredContent, b)
	}

	finalContent := append(toolResultBlocks, filteredContent...)
	if len(finalContent) == 0 {
		finalContent = []ContentBlock{{Type: "text", Text: "."}}
	}

	merged := Message{Role: "user", Content: finalContent}

	if c.logPath != "" {
		bs, _ := json.MarshalIndent(merged, "", "  ")
		writeLLMLog("Prompt", string(bs), c.logPath)
	}

	resp, err := c.backend.AskNative(ctx, merged, out)
	if err != nil {
		return nil, err
	}

	if resp != nil {
		writeLLMLog("Response", resp.Raw, c.logPath)
		if len(resp.ToolCalls) > 0 {
			c.mu.Lock()
			c.pendingToolIDs = make([]string, len(resp.ToolCalls))
			for i, tc := range resp.ToolCalls {
				c.pendingToolIDs[i] = tc.ID
			}
			c.mu.Unlock()
		}
	}

	return resp, nil
}

// mapToContentBlock converts a map[string]any to a ContentBlock.
func mapToContentBlock(m map[string]any) ContentBlock {
	t, _ := m["type"].(string)
	b := ContentBlock{Type: t}
	switch t {
	case "text":
		b.Text, _ = m["text"].(string)
	case "thinking":
		b.Thinking, _ = m["thinking"].(string)
		b.Signature, _ = m["signature"].(string)
	case "tool_use":
		b.ID, _ = m["id"].(string)
		b.Name, _ = m["name"].(string)
		b.Input, _ = m["input"].(map[string]any)
	case "tool_result":
		b.ToolUseID, _ = m["tool_use_id"].(string)
		b.Content, _ = m["content"].(string)
	}
	return b
}

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

// writeLLMLog writes a prompt/response log entry to a file.
// Mirrors llmcore.py::_write_llm_log.
func writeLLMLog(label, content, logPath string) {
	if logPath == "" {
		dir := filepath.Join(ScriptDir(), "temp", "model_responses")
		logPath = filepath.Join(dir, fmt.Sprintf("model_responses_%d.txt", os.Getpid()))
	}
	_ = os.MkdirAll(filepath.Dir(logPath), 0o755)
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	ts := time.Now().Format("2006-01-02 15:04:05")
	fmt.Fprintf(f, "=== %s === %s\n%s\n\n", label, ts, content)
}

// deepCopyTools deep-copies a slice of Tool maps via JSON round-trip.
func deepCopyTools(tools []Tool) []Tool {
	if tools == nil {
		return nil
	}
	bs, err := json.Marshal(tools)
	if err != nil {
		return tools
	}
	var out []Tool
	if err := json.Unmarshal(bs, &out); err != nil {
		return tools
	}
	return out
}
