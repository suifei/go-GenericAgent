package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
)

// StepOutcome is returned by each tool dispatch.
// Mirrors agent_loop.py::StepOutcome.
type StepOutcome struct {
	Data       any
	NextPrompt string
	ShouldExit bool
}

// ToolCallInfo is the parsed form of one tool call from the LLM response.
type ToolCallInfo struct {
	ToolName string
	Args     map[string]any
	ID       string
}

// Handler is the interface that GenericAgentHandler must implement.
// Mirrors agent_loop.py::BaseHandler.
type Handler interface {
	// Dispatch routes a tool call to the appropriate do_* method.
	Dispatch(ctx context.Context, toolName string, args map[string]any, response *llm.MockResponse, index, toolNum int, out chan<- string) (*StepOutcome, error)
	// TurnEndCallback is called at the end of each turn.
	// Returns the (possibly modified) nextPrompt to use for the next turn.
	TurnEndCallback(response *llm.MockResponse, toolCalls []ToolCallInfo, toolResults []map[string]any, turn int, nextPrompt string, exitReason map[string]any, out chan<- string) string
	// SetMaxTurns sets the maximum number of turns.
	SetMaxTurns(int)
	// GetMaxTurns returns the current max turns.
	GetMaxTurns() int
	// SetCurrentTurn sets the current turn number.
	SetCurrentTurn(int)
	// PopDoneHook pops the first done hook, returns it and true if available.
	PopDoneHook() (string, bool)
}

// ─────────────────────────────────────────────────────────────────────────────
// AgentRunnerLoop
// ─────────────────────────────────────────────────────────────────────────────

// AgentRunnerLoop is the core agent loop.
// It sends streaming chunks to out and returns an exit_reason map when done.
// Mirrors agent_loop.py::agent_runner_loop.
func AgentRunnerLoop(
	ctx context.Context,
	client llm.LLMClient,
	systemPrompt string,
	userInput string,
	handler Handler,
	tools []llm.Tool,
	maxTurns int,
	verbose bool,
	initialUserContent *string,
	out chan<- string,
) (map[string]any, error) {
	startContent := userInput
	if initialUserContent != nil {
		startContent = *initialUserContent
	}
	messages := []map[string]any{
		{"role": "system", "content": systemPrompt},
		{"role": "user", "content": startContent},
	}

	handler.SetMaxTurns(maxTurns)
	turn := 0
	var response *llm.MockResponse
	var exitReason map[string]any

	for turn < handler.GetMaxTurns() {
		turn++
		handler.SetCurrentTurn(turn)

		turnStr := fmt.Sprintf("LLM Running (Turn %d) ...", turn)
		if verbose {
			turnStr = "**" + turnStr + "**"
		}
		out <- "\n\n" + turnStr + "\n\n"

		// Every 10 turns reset last_tools to avoid context degradation
		if turn%10 == 0 {
			client.SetLastTools("")
		}

		// Call LLM
		var llmErr error
		if verbose {
			response, llmErr = client.Chat(ctx, messages, tools, out)
			out <- "\n\n"
		} else {
			tmpCh := make(chan string, 512)
			var rawContent strings.Builder
			done := make(chan struct{})
			go func() {
				defer close(done)
				for chunk := range tmpCh {
					rawContent.WriteString(chunk)
				}
			}()
			response, llmErr = client.Chat(ctx, messages, tools, tmpCh)
			close(tmpCh)
			<-done
			if response != nil {
				cleaned := cleanContent(response.Content)
				if cleaned != "" {
					out <- cleaned + "\n"
				}
			}
		}
		if llmErr != nil {
			out <- fmt.Sprintf("!!!Error: LLM: %v\n", llmErr)
			return map[string]any{"result": "LLM_ERROR", "error": llmErr.Error()}, llmErr
		}
		if response == nil {
			response = &llm.MockResponse{}
		}

		// Build tool calls list
		var toolCalls []ToolCallInfo
		if len(response.ToolCalls) == 0 {
			toolCalls = []ToolCallInfo{{ToolName: "no_tool", Args: map[string]any{}}}
		} else {
			for _, tc := range response.ToolCalls {
				var args map[string]any
				if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
					args = map[string]any{}
				}
				toolCalls = append(toolCalls, ToolCallInfo{
					ToolName: tc.Function.Name,
					Args:     args,
					ID:       tc.ID,
				})
			}
		}

		var toolResults []map[string]any
		nextPrompts := map[string]bool{}
		exitReason = nil

		for ii, tc := range toolCalls {
			toolName, args, tid := tc.ToolName, tc.Args, tc.ID
			if toolName != "no_tool" {
				if verbose {
					out <- fmt.Sprintf("🛠️ Tool: `%s`  📥 args:\n````text\n%s\n````\n",
						toolName, getPrettyJSON(args))
				} else {
					out <- fmt.Sprintf("🛠️ %s(%s)\n\n\n", toolName, compactToolArgs(toolName, args))
				}
			}

			if verbose {
				out <- "`````\n"
			}
			outcome, dispErr := handler.Dispatch(ctx, toolName, args, response, ii, len(toolCalls), out)
			if verbose {
				out <- "`````\n"
			}
			if dispErr != nil {
				outcome = &StepOutcome{Data: nil, NextPrompt: fmt.Sprintf("Error: %v", dispErr)}
			}
			if outcome == nil {
				outcome = &StepOutcome{NextPrompt: "\n"}
			}

			if outcome.ShouldExit {
				exitReason = map[string]any{"result": "EXITED", "data": outcome.Data}
				break
			}
			if outcome.NextPrompt == "" {
				exitReason = map[string]any{"result": "CURRENT_TASK_DONE", "data": outcome.Data}
				break
			}
			if strings.HasPrefix(outcome.NextPrompt, "未知工具") {
				client.SetLastTools("")
			}
			if outcome.Data != nil && toolName != "no_tool" {
				dataStr := jsonEncode(outcome.Data)
				toolResults = append(toolResults, map[string]any{
					"tool_use_id": tid,
					"content":     dataStr,
				})
			}
			nextPrompts[outcome.NextPrompt] = true
		}

		if len(nextPrompts) == 0 || exitReason != nil {
			hook, hasHook := handler.PopDoneHook()
			if !hasHook || exitReason["result"] == "EXITED" {
				break
			}
			nextPrompts[hook] = true
		}

		nextPromptParts := make([]string, 0, len(nextPrompts))
		for p := range nextPrompts {
			nextPromptParts = append(nextPromptParts, p)
		}
		nextPrompt := strings.Join(nextPromptParts, "\n")

		nextPrompt = handler.TurnEndCallback(response, toolCalls, toolResults, turn, nextPrompt, exitReason, out)

		messages = []map[string]any{
			{"role": "user", "content": nextPrompt, "tool_results": toolResultsToAny(toolResults)},
		}
	}

	if exitReason != nil {
		handler.TurnEndCallback(response, nil, nil, turn, "", exitReason, out)
	}
	if exitReason == nil {
		return map[string]any{"result": "MAX_TURNS_EXCEEDED"}, nil
	}
	return exitReason, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

func jsonEncode(v any) string {
	bs, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(bs)
}

func toolResultsToAny(trs []map[string]any) []any {
	if trs == nil {
		return nil
	}
	result := make([]any, len(trs))
	for i, tr := range trs {
		result[i] = tr
	}
	return result
}

func getPrettyJSON(data map[string]any) string {
	if script, ok := data["script"].(string); ok {
		cp := make(map[string]any, len(data))
		for k, v := range data {
			cp[k] = v
		}
		cp["script"] = strings.ReplaceAll(script, "; ", ";\n  ")
		data = cp
	}
	bs, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", data)
	}
	return strings.ReplaceAll(string(bs), `\n`, "\n")
}

func compactToolArgs(name string, args map[string]any) string {
	a := make(map[string]any)
	for k, v := range args {
		if k != "_index" {
			a[k] = v
		}
	}
	if p, ok := a["path"].(string); ok {
		parts := strings.Split(strings.ReplaceAll(p, "\\", "/"), "/")
		a["path"] = parts[len(parts)-1]
	}
	if name == "update_working_checkpoint" {
		s, _ := a["key_info"].(string)
		if len(s) > 60 {
			return s[:60] + "..."
		}
		return s
	}
	if name == "ask_user" {
		s, _ := a["question"].(string)
		if len(s) > 60 {
			return s[:60] + "..."
		}
		return s
	}
	bs, _ := json.Marshal(a)
	s := string(bs)
	if len(s) > 120 {
		return s[:120] + "..."
	}
	return s
}

// cleanContent removes code blocks, file_content tags, tool_use tags
// and collapses excessive newlines.
// Mirrors agent_loop.py::_clean_content.
func cleanContent(text string) string {
	if text == "" {
		return ""
	}
	// Remove tags
	replacers := []struct{ old, new_ string }{
		{"<file_content>", ""},
		{"</file_content>", ""},
	}
	for _, r := range replacers {
		text = strings.ReplaceAll(text, r.old, r.new_)
	}
	return strings.TrimSpace(text)
}
