package llm

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// AutoMakeURL builds the full API endpoint URL.
// Mirrors llmcore.py::auto_make_url.
func AutoMakeURL(base, path string) string {
	b := strings.TrimRight(base, "/")
	p := strings.Trim(path, "/")
	if strings.HasSuffix(b, "$") {
		return strings.TrimRight(b[:len(b)-1], "/")
	}
	if strings.HasSuffix(b, p) {
		return b
	}
	versionRe := regexp.MustCompile(`/v\d+(/|$)`)
	if versionRe.MatchString(b) {
		return b + "/" + p
	}
	return b + "/v1/" + p
}

// TryParse attempts to parse a potentially dirty JSON string.
// Mirrors llmcore.py::tryparse.
func TryParse(s string) (map[string]any, error) {
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err == nil {
		return m, nil
	}
	cleaned := strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "`"))
	cleaned = strings.TrimPrefix(cleaned, "json\n")
	cleaned = strings.TrimSpace(cleaned)
	if err := json.Unmarshal([]byte(cleaned), &m); err == nil {
		return m, nil
	}
	if len(cleaned) > 0 {
		if err := json.Unmarshal([]byte(cleaned[:len(cleaned)-1]), &m); err == nil {
			return m, nil
		}
	}
	if idx := strings.LastIndex(cleaned, "}"); idx >= 0 {
		if err := json.Unmarshal([]byte(cleaned[:idx+1]), &m); err == nil {
			return m, nil
		}
	}
	// Strip stray XML content that leaks between a closing string quote and the closing
	// braces when a model confuses <tool_use> JSON context with XML tag context.
	// Handles both ">}}" (stray >) and "</}}" (stray </) patterns.
	if fixed := regexp.MustCompile(`"[<>/][^"{}]*?(}+)$`).ReplaceAllString(cleaned, `"$1`); fixed != cleaned {
		if err := json.Unmarshal([]byte(fixed), &m); err == nil {
			return m, nil
		}
	}
	n := 100
	if len(s) < n {
		n = len(s)
	}
	return nil, fmt.Errorf("failed to parse JSON: %s", s[:n])
}

// tryParseToolArgs splits concatenated JSON objects like {..}{..}.
// Mirrors llmcore.py::_try_parse_tool_args.
func tryParseToolArgs(raw string) []map[string]any {
	if raw == "" {
		return []map[string]any{{}}
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err == nil {
		return []map[string]any{m}
	}
	parts := splitConcatJSON(raw)
	if len(parts) > 1 {
		var result []map[string]any
		for _, p := range parts {
			var pm map[string]any
			if err := json.Unmarshal([]byte(p), &pm); err != nil {
				return []map[string]any{{"_raw": raw}}
			}
			result = append(result, pm)
		}
		return result
	}
	return []map[string]any{{"_raw": raw}}
}

var splitConcatJSONRe = regexp.MustCompile(`}(\s*)\{`)

func splitConcatJSON(s string) []string {
	// Split on }{
	var parts []string
	start := 0
	depth := 0
	for i, ch := range s {
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				parts = append(parts, s[start:i+1])
				start = i + 1
			}
		}
	}
	_ = splitConcatJSONRe
	return parts
}

// CompressHistoryTags compresses older messages to save tokens.
// Mirrors llmcore.py::compress_history_tags.
func CompressHistoryTags(messages []Message, keepRecent, maxLen int, force bool) {
	compressionCallCount++
	if force {
		compressionCallCount = 0
	}
	if compressionCallCount%5 != 0 {
		return
	}

	histPat := regexp.MustCompile(`<(history|key_info|earlier_context)>[\s\S]*?</(?:history|key_info|earlier_context)>`)
	thinkPat := regexp.MustCompile(`(<(?:thinking|think|tool_use|tool_result)>)([\s\S]*?)(</(?:thinking|think|tool_use|tool_result)>)`)

	trunc := func(s string) string {
		if len(s) <= maxLen {
			return s
		}
		half := maxLen / 2
		return s[:half] + "\n...[Truncated]...\n" + s[len(s)-half:]
	}
	truncText := func(s string) string {
		s = histPat.ReplaceAllStringFunc(s, func(m string) string {
			// Extract tag name
			tagRe := regexp.MustCompile(`<(history|key_info|earlier_context)>`)
			tag := tagRe.FindStringSubmatch(m)
			if len(tag) > 1 {
				return "<" + tag[1] + ">[...]</" + tag[1] + ">"
			}
			return m
		})
		s = thinkPat.ReplaceAllStringFunc(s, func(m string) string {
			sub := thinkPat.FindStringSubmatch(m)
			if len(sub) == 4 {
				return sub[1] + trunc(sub[2]) + sub[3]
			}
			return m
		})
		return s
	}

	for i, msg := range messages {
		if i >= len(messages)-keepRecent {
			break
		}
		switch c := msg.Content.(type) {
		case string:
			messages[i].Content = truncText(c)
		case []ContentBlock:
			for j, b := range c {
				switch b.Type {
				case "text":
					c[j].Text = truncText(b.Text)
				case "tool_result":
					if s, ok := b.Content.(string); ok {
						c[j].Content = trunc(s)
					}
				case "tool_use":
					for k, v := range b.Input {
						if s, ok := v.(string); ok {
							b.Input[k] = trunc(s)
						}
					}
				}
			}
		}
	}
}

var compressionCallCount int

// TrimMessagesHistory removes old messages when history exceeds context window.
// Mirrors llmcore.py::trim_messages_history.
func TrimMessagesHistory(history *[]Message, contextWin int) {
	cap_ := contextWin * 3
	target := int(float64(cap_) * 0.6)
	cost := func() int {
		b, _ := json.Marshal(*history)
		return len(b)
	}
	CompressHistoryTags(*history, 10, 800, false)
	if cost() <= cap_ {
		return
	}
	CompressHistoryTags(*history, 4, 800, true)
	if cost() <= target {
		return
	}
	for len(*history) > 9 && cost() > target {
		*history = (*history)[1:]
		for len(*history) > 0 && (*history)[0].Role != "user" {
			*history = (*history)[1:]
		}
		if len(*history) > 0 && (*history)[0].Role == "user" {
			(*history)[0] = sanitizeLeadingUserMsg((*history)[0])
		}
	}
}

func sanitizeLeadingUserMsg(msg Message) Message {
	blocks := ContentToBlocks(msg.Content)
	if blocks == nil {
		return msg
	}
	var texts []string
	for _, b := range blocks {
		if b.Type == "tool_result" {
			if s, ok := b.Content.(string); ok {
				texts = append(texts, s)
			}
		} else if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	combined := ""
	for i, t := range texts {
		if i > 0 {
			combined += "\n"
		}
		combined += t
	}
	msg.Content = []ContentBlock{{Type: "text", Text: combined}}
	return msg
}

// FixMessages normalizes a Claude-format message list.
// Mirrors llmcore.py::_fix_messages.
func FixMessages(messages []Message) []Message {
	if len(messages) == 0 {
		return messages
	}
	wrap := func(c any) []ContentBlock {
		if blocks, ok := c.([]ContentBlock); ok {
			return blocks
		}
		return []ContentBlock{{Type: "text", Text: fmt.Sprintf("%v", c)}}
	}

	var fixed []Message
	for _, m := range messages {
		if len(fixed) > 0 && m.Role == fixed[len(fixed)-1].Role {
			// Merge consecutive same-role messages
			last := &fixed[len(fixed)-1]
			lastBlocks := wrap(last.Content)
			newBlocks := wrap(m.Content)
			lastBlocks = append(lastBlocks, ContentBlock{Type: "text", Text: "\n"})
			lastBlocks = append(lastBlocks, newBlocks...)
			last.Content = lastBlocks
			continue
		}
		// Check for missing tool_result refs
		if len(fixed) > 0 && fixed[len(fixed)-1].Role == "assistant" && m.Role == "user" {
			uses := toolUseIDs(wrap(fixed[len(fixed)-1].Content))
			hasIDs := toolResultIDs(wrap(m.Content))
			var missing []string
			for _, id := range uses {
				found := false
				for _, h := range hasIDs {
					if h == id {
						found = true
						break
					}
				}
				if !found {
					missing = append(missing, id)
				}
			}
			if len(missing) > 0 {
				var synthResults []ContentBlock
				for _, id := range missing {
					synthResults = append(synthResults, ContentBlock{
						Type:      "tool_result",
						ToolUseID: id,
						Content:   "(error)",
					})
				}
				mBlocks := wrap(m.Content)
				m.Content = append(synthResults, mBlocks...)
			}
		}
		fixed = append(fixed, m)
	}
	// Ensure first message is role:user
	for len(fixed) > 0 && fixed[0].Role != "user" {
		fixed = fixed[1:]
	}
	return fixed
}

func toolUseIDs(blocks []ContentBlock) []string {
	var ids []string
	for _, b := range blocks {
		if b.Type == "tool_use" && b.ID != "" {
			ids = append(ids, b.ID)
		}
	}
	return ids
}

func toolResultIDs(blocks []ContentBlock) []string {
	var ids []string
	for _, b := range blocks {
		if b.Type == "tool_result" && b.ToolUseID != "" {
			ids = append(ids, b.ToolUseID)
		}
	}
	return ids
}

// DropUnsignedThinking removes thinking blocks without a signature.
// Mirrors llmcore.py::_drop_unsigned_thinking.
func DropUnsignedThinking(messages []Message) []Message {
	for i, msg := range messages {
		if blocks, ok := msg.Content.([]ContentBlock); ok {
			var kept []ContentBlock
			for _, b := range blocks {
				if b.Type == "thinking" && b.Signature == "" {
					continue
				}
				kept = append(kept, b)
			}
			messages[i].Content = kept
		}
	}
	return messages
}

// OpenAIToolsToClaude converts OpenAI tool format to Claude format.
// Mirrors llmcore.py::openai_tools_to_claude.
func OpenAIToolsToClaude(tools []Tool) []Tool {
	var result []Tool
	for _, t := range tools {
		if _, hasInputSchema := t["input_schema"]; hasInputSchema {
			result = append(result, t)
			continue
		}
		fn, ok := t["function"].(map[string]any)
		if !ok {
			fn = t
		}
		ct := Tool{
			"name":         fn["name"],
			"description":  fn["description"],
			"input_schema": fn["parameters"],
		}
		if ct["input_schema"] == nil {
			ct["input_schema"] = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		result = append(result, ct)
	}
	return result
}

// EnsureTextBlock injects a synthetic text block when only thinking is present.
// Mirrors llmcore.py::_ensure_text_block.
// Returns the injected text, or "" if nothing was injected.
func EnsureTextBlock(blocks []ContentBlock) string {
	for _, b := range blocks {
		if b.Type == "text" {
			return ""
		}
	}
	var thinking string
	for _, b := range blocks {
		if b.Type == "thinking" {
			thinking = b.Thinking
			break
		}
	}
	if thinking == "" {
		return ""
	}
	line := thinking
	if idx := strings.Index(line, "\n"); idx >= 0 {
		line = line[:idx]
	}
	if len(line) > 60 {
		line = line[:60] + "..."
	}
	txt := "<summary>" + line + "</summary>"
	return txt
}

// str safely converts any value to string.
func str(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

// minInt returns the smaller of two ints.
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// maxInt returns the larger of two ints.
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
