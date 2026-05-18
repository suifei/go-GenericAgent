package llm

import (
	"encoding/json"
	"fmt"
)

// ContentBlock represents one element of an LLM response content array.
// Type: "text" | "thinking" | "tool_use" | "tool_result"
type ContentBlock struct {
	Type         string            `json:"type"`
	Text         string            `json:"text,omitempty"`
	Thinking     string            `json:"thinking,omitempty"`
	Signature    string            `json:"signature,omitempty"`
	ID           string            `json:"id,omitempty"`
	Name         string            `json:"name,omitempty"`
	Input        map[string]any    `json:"input,omitempty"`
	Content      any               `json:"content,omitempty"`     // for tool_result
	ToolUseID    string            `json:"tool_use_id,omitempty"` // for tool_result
	CacheControl map[string]string `json:"cache_control,omitempty"`
}

// MockFunction holds the name and JSON-serialized arguments of a tool call.
type MockFunction struct {
	Name      string
	Arguments string // JSON-encoded string
}

// MockToolCall represents a single tool call from the LLM.
type MockToolCall struct {
	Function MockFunction
	ID       string
}

// NewMockToolCall creates a MockToolCall, encoding args as JSON string.
func NewMockToolCall(name string, args any, id string) *MockToolCall {
	var argStr string
	switch v := args.(type) {
	case string:
		argStr = v
	case nil:
		argStr = "{}"
	default:
		b, err := json.Marshal(v)
		if err != nil {
			argStr = "{}"
		} else {
			argStr = string(b)
		}
	}
	return &MockToolCall{
		Function: MockFunction{Name: name, Arguments: argStr},
		ID:       id,
	}
}

// MockResponse is the unified response type from all clients.
type MockResponse struct {
	Thinking   string
	Content    string
	ToolCalls  []*MockToolCall
	Raw        string
	StopReason string
}

// ToolResult is a tool execution result attached to a user message.
type ToolResult struct {
	ToolUseID string `json:"tool_use_id"`
	Content   string `json:"content"`
}

// Message represents a message in the conversation.
type Message struct {
	Role        string       // "system", "user", "assistant"
	Content     any          // string or []ContentBlock
	ToolResults []ToolResult // for user messages (from tool dispatch)
}

// Tool is a JSON Schema tool definition (OpenAI/Anthropic format).
type Tool = map[string]any

// ContentToBlocks converts a Message.Content value into a []ContentBlock.
func ContentToBlocks(c any) []ContentBlock {
	switch v := c.(type) {
	case []ContentBlock:
		return v
	case string:
		if v == "" {
			return nil
		}
		return []ContentBlock{{Type: "text", Text: v}}
	case nil:
		return nil
	default:
		return []ContentBlock{{Type: "text", Text: fmt.Sprintf("%v", v)}}
	}
}

// ContentToString extracts plain text from a Message.Content value.
func ContentToString(c any) string {
	switch v := c.(type) {
	case string:
		return v
	case []ContentBlock:
		var parts []string
		for _, b := range v {
			if b.Type == "text" && b.Text != "" {
				parts = append(parts, b.Text)
			}
		}
		result := ""
		for i, p := range parts {
			if i > 0 {
				result += "\n"
			}
			result += p
		}
		return result
	default:
		return fmt.Sprintf("%v", v)
	}
}

// BlocksToMockResponse converts a content_blocks slice into a MockResponse.
func BlocksToMockResponse(blocks []ContentBlock) *MockResponse {
	var textParts, thinkingParts []string
	var toolCalls []*MockToolCall
	for _, b := range blocks {
		switch b.Type {
		case "text":
			textParts = append(textParts, b.Text)
		case "thinking":
			thinkingParts = append(thinkingParts, b.Thinking)
		case "tool_use":
			toolCalls = append(toolCalls, NewMockToolCall(b.Name, b.Input, b.ID))
		}
	}
	text := joinNonEmpty(textParts, "\n")
	thinking := joinNonEmpty(thinkingParts, "\n")
	stopReason := "end_turn"
	if len(toolCalls) > 0 {
		stopReason = "tool_use"
	}
	rawB, _ := json.Marshal(blocks)
	return &MockResponse{
		Thinking:   thinking,
		Content:    text,
		ToolCalls:  toolCalls,
		Raw:        string(rawB),
		StopReason: stopReason,
	}
}

func joinNonEmpty(ss []string, sep string) string {
	result := ""
	first := true
	for _, s := range ss {
		if s == "" {
			continue
		}
		if !first {
			result += sep
		}
		result += s
		first = false
	}
	return result
}
