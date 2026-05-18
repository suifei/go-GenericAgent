package llm

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// ParseClaudeSSE reads an Anthropic SSE stream, sends text chunks to out,
// and returns the full list of content blocks.
// Mirrors llmcore.py::_parse_claude_sse.
func ParseClaudeSSE(reader io.Reader, out chan<- string) ([]ContentBlock, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)

	var (
		blocks      []ContentBlock
		current     *ContentBlock
		toolJSONBuf strings.Builder
		stopReason  string
		gotMsgStop  bool
		warn        string
	)

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		dataStr := strings.TrimSpace(line[5:])
		if dataStr == "[DONE]" {
			break
		}
		var evt map[string]any
		if err := json.Unmarshal([]byte(dataStr), &evt); err != nil {
			fmt.Printf("[SSE] JSON parse error: %v, line: %.200s\n", err, dataStr)
			continue
		}

		evtType := str(evt["type"])
		switch evtType {
		case "message_start":
			if msg, ok := evt["message"].(map[string]any); ok {
				if usage, ok := msg["usage"].(map[string]any); ok {
					recordUsage(usage, "messages")
				}
			}

		case "content_block_start":
			block, _ := evt["content_block"].(map[string]any)
			blockType := str(block["type"])
			switch blockType {
			case "text":
				current = &ContentBlock{Type: "text"}
			case "thinking":
				current = &ContentBlock{Type: "thinking"}
			case "tool_use":
				current = &ContentBlock{
					Type: "tool_use",
					ID:   str(block["id"]),
					Name: str(block["name"]),
				}
				toolJSONBuf.Reset()
			}

		case "content_block_delta":
			delta, _ := evt["delta"].(map[string]any)
			deltaType := str(delta["type"])
			switch deltaType {
			case "text_delta":
				text := str(delta["text"])
				if current != nil && current.Type == "text" {
					current.Text += text
				}
				if text != "" {
					out <- text
				}
			case "thinking_delta":
				if current != nil && current.Type == "thinking" {
					current.Thinking += str(delta["thinking"])
				}
			case "signature_delta":
				if current != nil && current.Type == "thinking" {
					current.Signature += str(delta["signature"])
				}
			case "input_json_delta":
				toolJSONBuf.WriteString(str(delta["partial_json"]))
			}

		case "content_block_stop":
			if current != nil {
				if current.Type == "tool_use" {
					raw := toolJSONBuf.String()
					var inp map[string]any
					if raw != "" {
						if err := json.Unmarshal([]byte(raw), &inp); err != nil {
							inp = map[string]any{"_raw": raw}
						}
					} else {
						inp = map[string]any{}
					}
					current.Input = inp
				}
				blocks = append(blocks, *current)
				current = nil
			}

		case "message_delta":
			delta, _ := evt["delta"].(map[string]any)
			if sr := str(delta["stop_reason"]); sr != "" {
				stopReason = sr
			}
			if usage, ok := evt["usage"].(map[string]any); ok {
				if outTok, ok := usage["output_tokens"].(float64); ok && outTok > 0 {
					fmt.Printf("[Output] tokens=%d stop_reason=%s\n", int(outTok), stopReason)
				}
			}

		case "message_stop":
			gotMsgStop = true

		case "error":
			errMap, _ := evt["error"].(map[string]any)
			emsg := str(errMap["message"])
			if emsg == "" {
				emsg = fmt.Sprintf("%v", errMap)
			}
			warn = "\n\n!!!Error: SSE " + emsg
		}

		if warn != "" {
			break
		}
	}

	if err := scanner.Err(); err != nil && warn == "" {
		warn = fmt.Sprintf("\n\n!!!Error: scanner: %v", err)
	}

	// Finalize any open block
	if current != nil {
		if current.Type == "tool_use" {
			raw := toolJSONBuf.String()
			var inp map[string]any
			if raw != "" {
				if err := json.Unmarshal([]byte(raw), &inp); err != nil {
					inp = map[string]any{"_raw": raw}
				}
			} else {
				inp = map[string]any{}
			}
			current.Input = inp
		}
		blocks = append(blocks, *current)
	}

	if warn == "" {
		if !gotMsgStop && stopReason == "" {
			warn = "\n\n[!!! 流异常中断，未收到完整响应 !!!]"
		} else if stopReason == "max_tokens" {
			warn = "\n\n[!!! Response truncated: max_tokens !!!]"
		}
	}

	if warn != "" {
		fmt.Printf("[WARN] %s\n", strings.TrimSpace(warn))
		blocks = append(blocks, ContentBlock{Type: "text", Text: warn})
		out <- warn
	}

	return blocks, nil
}

// ParseOpenAISSE reads an OpenAI-compatible SSE stream.
// Mirrors llmcore.py::_parse_openai_sse.
func ParseOpenAISSE(reader io.Reader, apiMode string, out chan<- string) ([]ContentBlock, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)

	if apiMode == "responses" {
		return parseOpenAIResponsesSSE(scanner, out)
	}
	return parseOpenAIChatSSE(scanner, out)
}

func parseOpenAIResponsesSSE(scanner *bufio.Scanner, out chan<- string) ([]ContentBlock, error) {
	const apiMode = "responses"
	type fcEntry struct {
		id   string
		name string
		args strings.Builder
	}
	fcBuf := map[int]*fcEntry{}
	var contentText strings.Builder
	seenDelta := false

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		dataStr := strings.TrimSpace(line[5:])
		if dataStr == "[DONE]" {
			break
		}
		var evt map[string]any
		if err := json.Unmarshal([]byte(dataStr), &evt); err != nil {
			continue
		}
		etype := str(evt["type"])
		switch etype {
		case "response.output_text.delta":
			delta := str(evt["delta"])
			if delta != "" {
				seenDelta = true
				contentText.WriteString(delta)
				out <- delta
			}
		case "response.output_text.done":
			if !seenDelta {
				text := str(evt["text"])
				if text != "" {
					contentText.WriteString(text)
					out <- text
				}
			}
		case "response.output_item.added":
			item, _ := evt["item"].(map[string]any)
			if str(item["type"]) == "function_call" {
				idx := GetInt(evt, "output_index", 0)
				if idx == 0 {
					if f, ok := evt["output_index"].(float64); ok {
						idx = int(f)
					}
				}
				fcBuf[idx] = &fcEntry{
					id:   str(item["call_id"]),
					name: str(item["name"]),
				}
				if fcBuf[idx].id == "" {
					fcBuf[idx].id = str(item["id"])
				}
			}
		case "response.function_call_arguments.delta":
			idx := 0
			if f, ok := evt["output_index"].(float64); ok {
				idx = int(f)
			}
			if fc, ok := fcBuf[idx]; ok {
				fc.args.WriteString(str(evt["delta"]))
			}
		case "response.function_call_arguments.done":
			idx := 0
			if f, ok := evt["output_index"].(float64); ok {
				idx = int(f)
			}
			if fc, ok := fcBuf[idx]; ok {
				if args := str(evt["arguments"]); args != "" {
					fc.args.Reset()
					fc.args.WriteString(args)
				}
			}
		case "error":
			errMap, _ := evt["error"].(map[string]any)
			emsg := str(errMap["message"])
			if emsg != "" {
				msg := "!!!Error: " + emsg
				contentText.WriteString(msg)
				out <- msg
			}
		case "response.completed":
			if usage, ok := evt["response"].(map[string]any); ok {
				if u, ok := usage["usage"].(map[string]any); ok {
					recordUsage(u, apiMode)
				}
			}
		}
	}

	var blocks []ContentBlock
	if t := contentText.String(); t != "" {
		blocks = append(blocks, ContentBlock{Type: "text", Text: t})
	}
	for _, idx := range sortedKeys(fcBuf) {
		fc := fcBuf[idx]
		inps := tryParseToolArgs(fc.args.String())
		for i, inp := range inps {
			bid := fc.id
			if len(inps) > 1 {
				if bid != "" {
					bid = fmt.Sprintf("%s_%d", bid, i)
				} else {
					bid = fmt.Sprintf("split_%d", i)
				}
			}
			blocks = append(blocks, ContentBlock{
				Type:  "tool_use",
				ID:    bid,
				Name:  fc.name,
				Input: inp,
			})
		}
	}
	return blocks, nil
}

func parseOpenAIChatSSE(scanner *bufio.Scanner, out chan<- string) ([]ContentBlock, error) {
	type tcEntry struct {
		id   string
		name string
		args strings.Builder
	}
	tcBuf := map[int]*tcEntry{}
	var contentText strings.Builder
	var reasoningText strings.Builder

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		dataStr := strings.TrimSpace(line[5:])
		if dataStr == "[DONE]" {
			break
		}
		var evt map[string]any
		if err := json.Unmarshal([]byte(dataStr), &evt); err != nil {
			continue
		}

		choices, _ := evt["choices"].([]any)
		if len(choices) == 0 {
			if usage, ok := evt["usage"].(map[string]any); ok {
				recordUsage(usage, "chat_completions")
			}
			continue
		}
		ch, _ := choices[0].(map[string]any)
		delta, _ := ch["delta"].(map[string]any)

		if rc := str(delta["reasoning_content"]); rc != "" {
			reasoningText.WriteString(rc)
		}
		if content := str(delta["content"]); content != "" {
			contentText.WriteString(content)
			out <- content
		}

		if tcs, ok := delta["tool_calls"].([]any); ok {
			for _, tcRaw := range tcs {
				tc, _ := tcRaw.(map[string]any)
				idx := 0
				if f, ok := tc["index"].(float64); ok {
					idx = int(f)
				}
				fn, _ := tc["function"].(map[string]any)
				hasName := str(fn["name"]) != ""
				if _, exists := tcBuf[idx]; !exists {
					if hasName || len(tcBuf) == 0 {
						tcBuf[idx] = &tcEntry{}
					} else {
						// append to last
						for k := range tcBuf {
							idx = k
						}
					}
				}
				if hasName {
					tcBuf[idx].name = str(fn["name"])
				}
				if args := str(fn["arguments"]); args != "" {
					tcBuf[idx].args.WriteString(args)
				}
				if id := str(tc["id"]); id != "" && tcBuf[idx].id == "" {
					tcBuf[idx].id = id
				}
			}
		}

		if usage, ok := evt["usage"].(map[string]any); ok {
			recordUsage(usage, "chat_completions")
		}
	}

	var blocks []ContentBlock
	if rt := reasoningText.String(); rt != "" {
		blocks = append(blocks, ContentBlock{Type: "thinking", Thinking: rt})
	}
	if t := contentText.String(); t != "" {
		blocks = append(blocks, ContentBlock{Type: "text", Text: t})
	}
	for _, idx := range sortedKeys(tcBuf) {
		tc := tcBuf[idx]
		inps := tryParseToolArgs(tc.args.String())
		for i, inp := range inps {
			bid := tc.id
			if len(inps) > 1 {
				if bid != "" {
					bid = fmt.Sprintf("%s_%d", bid, i)
				} else {
					bid = fmt.Sprintf("split_%d", i)
				}
			}
			blocks = append(blocks, ContentBlock{
				Type:  "tool_use",
				ID:    bid,
				Name:  tc.name,
				Input: inp,
			})
		}
	}
	return blocks, nil
}

func recordUsage(usage map[string]any, apiMode string) {
	if usage == nil {
		return
	}
	switch apiMode {
	case "messages":
		ci, _ := usage["cache_creation_input_tokens"].(float64)
		cr, _ := usage["cache_read_input_tokens"].(float64)
		inp, _ := usage["input_tokens"].(float64)
		fmt.Printf("[Cache] input=%d creation=%d read=%d\n", int(inp), int(ci), int(cr))
	case "chat_completions":
		details, _ := usage["prompt_tokens_details"].(map[string]any)
		cached, _ := details["cached_tokens"].(float64)
		inp, _ := usage["prompt_tokens"].(float64)
		fmt.Printf("[Cache] input=%d cached=%d\n", int(inp), int(cached))
	case "responses":
		details, _ := usage["input_tokens_details"].(map[string]any)
		cached, _ := details["cached_tokens"].(float64)
		inp, _ := usage["input_tokens"].(float64)
		fmt.Printf("[Cache] input=%d cached=%d\n", int(inp), int(cached))
	}
}

// sortedKeys returns sorted keys of a map[int]*T.
func sortedKeys[T any](m map[int]*T) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// Simple insertion sort (small maps)
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j-1] > keys[j]; j-- {
			keys[j-1], keys[j] = keys[j], keys[j-1]
		}
	}
	return keys
}

// ParseTextToolCalls extracts tool calls from text (XML or JSON format).
// Mirrors llmcore.py::_parse_text_tool_calls.
func ParseTextToolCalls(content string) ([]*MockToolCall, string) {
	// Try XML tags: <tool_use>...</tool_use> or <tool_call>...</tool_call>
	xmlPat := `<(?:tool_use|tool_call)>([\s\S]{15,}?)</(?:tool_use|tool_call)>`
	xmlRe := regexp.MustCompile(xmlPat)
	matches := xmlRe.FindAllStringSubmatch(content, -1)

	var tcs []*MockToolCall
	for _, m := range matches {
		body := strings.TrimSpace(m[1])
		d, err := TryParse(body)
		if err != nil {
			continue
		}
		name, _ := d["name"].(string)
		if name == "" {
			continue
		}
		var args any
		if a, ok := d["arguments"]; ok {
			args = a
		} else if a, ok := d["args"]; ok {
			args = a
		} else if a, ok := d["input"]; ok {
			args = a
		} else {
			args = d
		}
		tcs = append(tcs, NewMockToolCall(name, args, ""))
	}
	if len(tcs) > 0 {
		remaining := xmlRe.ReplaceAllString(content, "")
		return tcs, strings.TrimSpace(remaining)
	}

	// Pass 1.5: <tool_use>NAME</tool_use> + sibling <key>value</key> argument tags.
	// Handles Qwen3-style: <tool_use>python</tool_use><code>...</code>
	// or <tool_use>file_read</tool_use><path>...</path>
	shortNameRe := regexp.MustCompile(`<(?:tool_use|tool_call)>([a-zA-Z_][a-zA-Z0-9_]*)</(?:tool_use|tool_call)>`)
	if shortM := shortNameRe.FindStringSubmatchIndex(content); shortM != nil {
		rawName := content[shortM[2]:shortM[3]]
		tail := content[shortM[1]:] // everything after </tool_use>
		// Collect sibling argument tags immediately following
		sibOpenTagRe := regexp.MustCompile(`<([a-zA-Z_][a-zA-Z0-9_]*)(\s[^>]*)?>`) //nolint:gocritic
		sibArgs := map[string]any{}
		scanPos := 0
		for {
			trimmed := strings.TrimLeft(tail[scanPos:], " \t\r\n")
			if len(trimmed) == 0 || !strings.HasPrefix(trimmed, "<") || strings.HasPrefix(trimmed, "</") {
				break
			}
			advance := len(tail[scanPos:]) - len(trimmed)
			scanPos += advance
			om := sibOpenTagRe.FindStringSubmatchIndex(tail[scanPos:])
			if om == nil || om[0] != 0 {
				break
			}
			tagName := tail[scanPos+om[2] : scanPos+om[3]]
			afterOpenTag := scanPos + om[1]
			closeTag := "</" + tagName + ">"
			ci := strings.Index(tail[afterOpenTag:], closeTag)
			if ci < 0 {
				break
			}
			body := strings.TrimSpace(tail[afterOpenTag : afterOpenTag+ci])
			argKey := tagName
			switch tagName {
			case "code", "command", "cmd", "script":
				argKey = "code"
			case "path", "file":
				argKey = "path"
			}
			sibArgs[argKey] = body
			scanPos = afterOpenTag + ci + len(closeTag)
		}
		if len(sibArgs) > 0 {
			toolName := rawName
			switch rawName {
			case "python", "py":
				toolName = "code_run"
				sibArgs["type"] = "python"
			case "shell", "bash", "sh", "exec", "run", "terminal":
				toolName = "code_run"
				sibArgs["type"] = "bash"
			case "powershell", "ps1", "pwsh":
				toolName = "code_run"
				sibArgs["type"] = "powershell"
			}
			before := strings.TrimSpace(content[:shortM[0]])
			after := strings.TrimSpace(tail[scanPos:])
			remaining := strings.TrimSpace(before + "\n" + after)
			return []*MockToolCall{NewMockToolCall(toolName, sibArgs, "")}, remaining
		}
	}

	// Try <code_run type="...">...</code_run> or similar tool XML tags (without backrefs).
	// Blacklist: tags that LLMs use for thinking/reasoning, never tool calls.
	nonToolTags := map[string]bool{
		"think": true, "summary": true,
		// Prevent <tool_use>/<tool_call> wrapper tags from being dispatched as tool names.
		// Also exclude common argument sibling tags from acting as tool names.
		"tool_use": true, "tool_call": true,
		"code": true, "command": true, "path": true, "content": true,
		"action": true, "url": true, "description": true,
	}
	openTagRe := regexp.MustCompile(`<([a-zA-Z_][a-zA-Z0-9_]*)(\s[^>]*)?>`)
	attrRe := regexp.MustCompile(`(\w+)=["']([^"']*)["']`)
	for _, openM := range openTagRe.FindAllStringSubmatchIndex(content, -1) {
		_, fullEnd := openM[0], openM[1]
		nameStart, nameEnd := openM[2], openM[3]
		attrStart, attrEnd := openM[4], openM[5]
		toolName := content[nameStart:nameEnd]
		if nonToolTags[toolName] {
			continue
		}
		closeTag := "</" + toolName + ">"
		closeIdx := strings.Index(content[fullEnd:], closeTag)
		if closeIdx < 0 {
			continue
		}
		code := strings.TrimSpace(content[fullEnd : fullEnd+closeIdx])
		if code == "" {
			continue
		}
		args := map[string]any{"code": code}
		if attrStart >= 0 && attrEnd >= 0 {
			for _, attr := range attrRe.FindAllStringSubmatch(content[attrStart:attrEnd], -1) {
				args[attr[1]] = attr[2]
			}
		}
		tcs = append(tcs, NewMockToolCall(toolName, args, ""))
		// Only take the first match to avoid greedy overlap
		break
	}
	if len(tcs) > 0 {
		// Remove all matched tool tags from content
		cleanRe := regexp.MustCompile(`(?s)<[a-zA-Z_][a-zA-Z0-9_]*(?:\s[^>]*)?>[\s\S]*?</[a-zA-Z_][a-zA-Z0-9_]*>`)
		remaining := cleanRe.ReplaceAllString(content, "")
		return tcs, strings.TrimSpace(remaining)
	}

	return nil, content
}
