package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
	"github.com/go-GenericAgent/go-GenericAgent/internal/loop"
)

// GenericAgentHandler implements loop.Handler.
// It holds tool state and implements the do_* methods.
// Mirrors ga.py::GenericAgentHandler.
type GenericAgentHandler struct {
	Parent      any // *GenericAgent (use any to avoid import cycle)
	Working     map[string]any
	CWD         string
	CurrentTurn int
	HistoryInfo []string
	CodeStop    chan struct{} // close to signal stop
	DoneHooks   []string
	maxTurns    int
	emptyCT     int
	// Tracer is an optional observability hook (e.g. Langfuse). Set by NewGenericAgent.
	Tracer Tracer
}

// Tracer is an optional observability interface. Implementations can record
// agent/tool/generation spans (e.g. Langfuse). A nil Tracer is safe — all
// methods are no-ops when Tracer is nil.
type Tracer interface {
	StartTask(userInput string) any                 // returns span handle
	EndTask(span any, output string)                //
	StartTool(name string, args map[string]any) any // returns span handle
	EndTool(span any, result any)                   //
	Flush()                                         //
}

// NewGenericAgentHandler creates a GenericAgentHandler.
func NewGenericAgentHandler(parent any, lastHistory []string, cwd string) *GenericAgentHandler {
	if cwd == "" {
		cwd = filepath.Join(ScriptDir(), "temp")
	}
	stop := make(chan struct{})
	h := &GenericAgentHandler{
		Parent:      parent,
		Working:     make(map[string]any),
		CWD:         cwd,
		HistoryInfo: lastHistory,
		CodeStop:    stop,
		maxTurns:    40,
	}
	return h
}

func (h *GenericAgentHandler) SetMaxTurns(n int)    { h.maxTurns = n }
func (h *GenericAgentHandler) GetMaxTurns() int     { return h.maxTurns }
func (h *GenericAgentHandler) SetCurrentTurn(n int) { h.CurrentTurn = n }
func (h *GenericAgentHandler) PopDoneHook() (string, bool) {
	if len(h.DoneHooks) == 0 {
		return "", false
	}
	hook := h.DoneHooks[0]
	h.DoneHooks = h.DoneHooks[1:]
	return hook, true
}

func (h *GenericAgentHandler) getAbsPath(path string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Clean(filepath.Join(h.CWD, path))
}

func (h *GenericAgentHandler) extractCodeBlock(response *llm.MockResponse, codeType string) string {
	if response == nil {
		return ""
	}
	var pat string
	switch codeType {
	case "python":
		pat = `python|py`
	case "powershell":
		pat = `powershell|ps1|pwsh`
	case "bash":
		pat = `bash|sh|shell`
	default:
		pat = regexp.QuoteMeta(codeType)
	}
	re := regexp.MustCompile("(?s)```(?:" + pat + ")\\n(.*?)\\n```")
	matches := re.FindAllStringSubmatch(response.Content, -1)
	if len(matches) == 0 {
		return ""
	}
	return strings.TrimSpace(matches[len(matches)-1][1])
}

// ─────────────────────────────────────────────────────────────────────────────
// Dispatch
// ─────────────────────────────────────────────────────────────────────────────

// Dispatch routes a tool call to the appropriate do_* method.
// Mirrors agent_loop.py::BaseHandler.dispatch.
func (h *GenericAgentHandler) Dispatch(ctx context.Context, toolName string, args map[string]any, response *llm.MockResponse, index, toolNum int, out chan<- string) (*loop.StepOutcome, error) {
	args["_index"] = index
	args["_tool_num"] = toolNum

	// Resolve tool name aliases before dispatch — models often guess wrong names.
	toolName = resolveToolAlias(toolName, args)

	// Optional tracing
	var tspan any
	if h.Tracer != nil {
		cleanArgs := make(map[string]any, len(args))
		for k, v := range args {
			if !strings.HasPrefix(k, "_") {
				cleanArgs[k] = v
			}
		}
		tspan = h.Tracer.StartTool(toolName, cleanArgs)
	}

	// Look up method
	type doFn func(ctx context.Context, args map[string]any, response *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error)
	methods := map[string]doFn{
		"code_run":                  h.doCodeRun,
		"ask_user":                  h.doAskUser,
		"file_patch":                h.doFilePatch,
		"file_write":                h.doFileWrite,
		"file_read":                 h.doFileRead,
		"update_working_checkpoint": h.doUpdateWorkingCheckpoint,
		"start_long_term_update":    h.doStartLongTermUpdate,
		"web_scan":                  h.doWebScan,
		"web_execute_js":            h.doWebExecuteJs,
		"no_tool":                   h.doNoTool,
	}

	fn, ok := methods[toolName]
	if !ok {
		if toolName == "bad_json" {
			msg, _ := args["msg"].(string)
			if msg == "" {
				msg = "bad_json"
			}
			return &loop.StepOutcome{Data: nil, NextPrompt: msg}, nil
		}
		out <- fmt.Sprintf("未知工具: %s\n", toolName)
		return &loop.StepOutcome{Data: nil, NextPrompt: fmt.Sprintf("未知工具 %s", toolName)}, nil
	}
	result, err := fn(ctx, args, response, out)
	if h.Tracer != nil {
		h.Tracer.EndTool(tspan, result)
	}
	return result, err
}

// ─────────────────────────────────────────────────────────────────────────────
// do_code_run
// ─────────────────────────────────────────────────────────────────────────────

func (h *GenericAgentHandler) doCodeRun(ctx context.Context, args map[string]any, response *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error) {
	codeType, _ := args["type"].(string)
	if codeType == "" {
		codeType = "python"
	}
	code, _ := args["code"].(string)
	if code == "" {
		code, _ = args["script"].(string)
	}
	if code == "" {
		code = h.extractCodeBlock(response, codeType)
		if code == "" {
			return &loop.StepOutcome{Data: "[Error] Code missing. Must use reply code block or 'script' arg.", NextPrompt: "\n"}, nil
		}
	}
	timeout := 60
	if t, ok := args["timeout"]; ok {
		switch v := t.(type) {
		case float64:
			timeout = int(v)
		case int:
			timeout = v
		}
	}
	rawPath, _ := args["cwd"].(string)
	if rawPath == "" {
		rawPath = "./"
	}
	cwd := filepath.Clean(filepath.Join(h.CWD, rawPath))
	codeCWD := h.CWD
	toolNum := 1
	if n, ok := args["_tool_num"].(int); ok {
		toolNum = n
	}
	maxLen := 10000 / toolNum

	result, err := CodeRun(ctx, code, codeType, timeout, cwd, codeCWD, h.CodeStop, maxLen, out)
	if err != nil {
		return &loop.StepOutcome{Data: map[string]any{"status": "error", "msg": err.Error()}, NextPrompt: "\n"}, nil
	}
	nextPrompt := h.getAnchorPrompt(getInt(args, "_index", 0) > 0)
	return &loop.StepOutcome{Data: result, NextPrompt: nextPrompt}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// do_ask_user
// ─────────────────────────────────────────────────────────────────────────────

func (h *GenericAgentHandler) doAskUser(_ context.Context, args map[string]any, _ *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error) {
	question, _ := args["question"].(string)
	if question == "" {
		question = "请提供输入："
	}
	var candidates []string
	if cs, ok := args["candidates"].([]any); ok {
		for _, c := range cs {
			candidates = append(candidates, fmt.Sprintf("%v", c))
		}
	}
	result := map[string]any{
		"status": "INTERRUPT",
		"intent": "HUMAN_INTERVENTION",
		"data":   map[string]any{"question": question, "candidates": candidates},
	}
	out <- "Waiting for your answer ...\n"
	return &loop.StepOutcome{Data: result, NextPrompt: "", ShouldExit: true}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// do_file_patch
// ─────────────────────────────────────────────────────────────────────────────

func (h *GenericAgentHandler) doFilePatch(ctx context.Context, args map[string]any, _ *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error) {
	path := h.getAbsPath(getString(args, "path", ""))
	out <- fmt.Sprintf("[Action] Patching file: %s\n", path)
	oldContent := getString(args, "old_content", "")
	newContent := getString(args, "new_content", "")
	var err error
	newContent, err = ExpandFileRefs(newContent, h.CWD)
	if err != nil {
		out <- fmt.Sprintf("[Status] ❌ 引用展开失败: %v\n", err)
		return &loop.StepOutcome{Data: map[string]any{"status": "error", "msg": err.Error()}, NextPrompt: "\n"}, nil
	}
	result := FilePatch(path, oldContent, newContent)
	out <- fmt.Sprintf("\n%v\n", result)
	nextPrompt := h.getAnchorPrompt(getInt(args, "_index", 0) > 0)
	return &loop.StepOutcome{Data: result, NextPrompt: nextPrompt}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// do_file_write
// ─────────────────────────────────────────────────────────────────────────────

var fileContentRE = regexp.MustCompile(`(?s)<file_content[^>]*>(.*?)</file_content>`)
var codeBlockRE = regexp.MustCompile("(?s)```[^\\n]*\\n([\\s\\S]*?)```")

func extractRobustContent(text string) string {
	tags := fileContentRE.FindAllStringSubmatch(text, -1)
	if len(tags) > 0 {
		return strings.TrimSpace(tags[len(tags)-1][1])
	}
	blocks := codeBlockRE.FindAllStringSubmatch(text, -1)
	if len(blocks) > 0 {
		return strings.TrimSpace(blocks[len(blocks)-1][1])
	}
	return ""
}

func (h *GenericAgentHandler) doFileWrite(_ context.Context, args map[string]any, response *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error) {
	path := h.getAbsPath(getString(args, "path", ""))
	mode := getString(args, "mode", "overwrite")
	actionStr := map[string]string{
		"prepend": "Prepending to",
		"append":  "Appending to",
	}
	action := actionStr[mode]
	if action == "" {
		action = "Overwriting"
	}
	out <- fmt.Sprintf("[Action] %s file: %s\n", action, filepath.Base(path))

	content := getString(args, "content", "")
	if content == "" && response != nil {
		content = extractRobustContent(response.Content)
	}
	if content == "" {
		out <- "[Status] ❌ 失败: 未在回复中找到<file_content>代码块内容\n"
		return &loop.StepOutcome{
			Data:       map[string]any{"status": "error", "msg": "No content found. Put content inside <file_content>...</file_content> tags in your reply body before call file_write."},
			NextPrompt: "\n",
		}, nil
	}

	newContent, err := ExpandFileRefs(content, h.CWD)
	if err != nil {
		out <- fmt.Sprintf("[Status] ❌ 引用展开失败: %v\n", err)
		return &loop.StepOutcome{Data: map[string]any{"status": "error", "msg": err.Error()}, NextPrompt: "\n"}, nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		out <- fmt.Sprintf("[Status] ❌ 创建目录失败: %v\n", err)
		return &loop.StepOutcome{Data: map[string]any{"status": "error", "msg": err.Error()}, NextPrompt: "\n"}, nil
	}

	var writeErr error
	switch mode {
	case "prepend":
		old, _ := os.ReadFile(path)
		writeErr = os.WriteFile(path, append([]byte(newContent), old...), 0o644)
	case "append":
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			writeErr = err
		} else {
			_, writeErr = f.WriteString(newContent)
			f.Close()
		}
	default:
		writeErr = os.WriteFile(path, []byte(newContent), 0o644)
	}

	if writeErr != nil {
		out <- fmt.Sprintf("[Status] ❌ 写入异常: %v\n", writeErr)
		return &loop.StepOutcome{Data: map[string]any{"status": "error", "msg": writeErr.Error()}, NextPrompt: "\n"}, nil
	}
	out <- fmt.Sprintf("[Status] ✅ %s 成功 (%d bytes)\n", strings.Title(mode), len(newContent))
	nextPrompt := h.getAnchorPrompt(getInt(args, "_index", 0) > 0)
	return &loop.StepOutcome{Data: map[string]any{"status": "success", "writed_bytes": len(newContent)}, NextPrompt: nextPrompt}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// do_file_read
// ─────────────────────────────────────────────────────────────────────────────

func (h *GenericAgentHandler) doFileRead(_ context.Context, args map[string]any, _ *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error) {
	path := h.getAbsPath(getString(args, "path", ""))
	out <- fmt.Sprintf("\n[Action] Reading file: %s\n", path)
	start := getInt(args, "start", 1)
	count := getInt(args, "count", 200)
	keyword := getString(args, "keyword", "")
	showLineNos := getBool(args, "show_linenos", true)
	toolNum := getInt(args, "_tool_num", 1)
	if toolNum < 1 {
		toolNum = 1
	}
	result := FileRead(path, start, count, keyword, showLineNos)
	if showLineNos && !strings.HasPrefix(result, "Error:") {
		result = "由于设置了show_linenos，以下返回信息为：(行号|)内容 。\n" + result
	}
	if strings.Contains(result, " ... [TRUNCATED]") {
		result += "\n\n（某些行被截断，如需完整内容可改用 code_run 读取）"
	}
	maxLen := 15000 / toolNum
	result = SmartFormat(result, maxLen, "\n\n[omitted long content]\n\n")
	nextPrompt := h.getAnchorPrompt(getInt(args, "_index", 0) > 0)
	LogMemoryAccess(path)
	if strings.Contains(path, "memory") || strings.Contains(path, "sop") {
		nextPrompt += "\n[SYSTEM TIPS] 正在读取记忆或SOP文件，若决定按sop执行请提取sop中的关键点（特别是靠后的）update working memory."
	}
	return &loop.StepOutcome{Data: result, NextPrompt: nextPrompt}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// do_update_working_checkpoint
// ─────────────────────────────────────────────────────────────────────────────

func (h *GenericAgentHandler) doUpdateWorkingCheckpoint(_ context.Context, args map[string]any, _ *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error) {
	keyInfo := getString(args, "key_info", "")
	relatedSOP := getString(args, "related_sop", "")
	if _, ok := args["key_info"]; ok {
		h.Working["key_info"] = keyInfo
	}
	if _, ok := args["related_sop"]; ok {
		h.Working["related_sop"] = relatedSOP
	}
	h.Working["passed_sessions"] = 0
	out <- "[Info] Updated key_info and related_sop.\n"
	nextPrompt := h.getAnchorPrompt(getInt(args, "_index", 0) > 0)
	return &loop.StepOutcome{Data: map[string]any{"result": "working key_info updated"}, NextPrompt: nextPrompt}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// do_start_long_term_update
// ─────────────────────────────────────────────────────────────────────────────

func (h *GenericAgentHandler) doStartLongTermUpdate(_ context.Context, _ map[string]any, _ *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error) {
	prompt := `### [总结提炼经验] 既然你觉得当前任务有重要信息需要记忆，请提取最近一次任务中【事实验证成功且长期有效】的环境事实、用户偏好、重要步骤，更新记忆。
本工具是标记开启结算过程，若已在更新记忆过程或没有值得记忆的点，忽略本次调用。
**如果没有经验证的，未来能用上的信息，忽略本次调用！**
**只能提取行动验证成功的信息**：
- **环境事实**（路径/凭证/配置）→ ` + "`file_patch`" + ` 更新 L2，同步 L1
- **复杂任务经验**（关键坑点/前置条件/重要步骤）→ L3 精简 SOP（只记你被坑得多次重试的核心要点）
**禁止**：临时变量、具体推理过程、未验证信息、通用常识、你可以轻松复现的细节、只是做了但没有验证的信息
**操作**：严格遵循提供的L0的记忆更新SOP。先 ` + "`file_read`" + ` 看现有 → 判断类型 → 最小化更新 → 无新内容跳过，保证对记忆库最小局部修改。
` + GetGlobalMemory()

	out <- "[Info] Start distilling good memory for long-term storage.\n"
	sopPath := filepath.Join(ScriptDir(), "memory", "memory_management_sop.md")
	var result string
	if _, err := os.Stat(sopPath); err == nil {
		result = "This is L0:\n" + FileRead(sopPath, 1, 200, "", false)
	} else {
		result = "Memory Management SOP not found. Do not update memory."
	}
	return &loop.StepOutcome{Data: result, NextPrompt: prompt}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// do_no_tool
// ─────────────────────────────────────────────────────────────────────────────

func (h *GenericAgentHandler) doNoTool(ctx context.Context, _ map[string]any, response *llm.MockResponse, out chan<- string) (*loop.StepOutcome, error) {
	content := ""
	thinking := ""
	if response != nil {
		content = response.Content
		thinking = response.Thinking
	}
	if strings.TrimSpace(content) == "" && strings.TrimSpace(thinking) == "" {
		out <- "[Warn] LLM returned an empty response. Retrying...\n"
		return h.retryOrExit("[System] Blank response, regenerate and tooluse"), nil
	}
	tailContent := content
	if len(tailContent) > 100 {
		tailContent = tailContent[len(tailContent)-100:]
	}
	if strings.Contains(tailContent, "[!!! 流异常中断") || strings.Contains(tailContent, "!!!Error:") {
		return h.retryOrExit("[System] Incomplete response. Regenerate and tooluse."), nil
	}
	if strings.Contains(tailContent, "max_tokens !!!]") {
		return h.retryOrExit("[System] max_tokens limit reached. Use multi small steps to do it."), nil
	}
	// Plan mode completion interception: block "done" claims that skip VERIFY.
	// Mirrors ga.py::GenericAgentHandler.do_no_tool plan mode check.
	if h.inPlanMode() != "" {
		planKeywords := []string{"任务完成", "全部完成", "已完成所有", "🏁"}
		hasKW := false
		for _, kw := range planKeywords {
			if strings.Contains(content, kw) {
				hasKW = true
				break
			}
		}
		if hasKW && !strings.Contains(content, "VERDICT") && !strings.Contains(content, "[VERIFY]") && !strings.Contains(content, "验证subagent") {
			out <- "[Warn] Plan模式完成声明拦截。\n"
			return &loop.StepOutcome{Data: nil, NextPrompt: "⛔ [验证拦截] 检测到你在plan模式下声称完成，但未执行[VERIFY]验证步骤。请先按plan_sop §四启动验证subagent，获得VERDICT后才能声称完成。"}, nil
		}
	}
	// Auto-execute trailing code block (Go enhancement over Python nudge).
	// Mirrors tools_schema: "Reply code block is executed if no script arg".
	langBlockRe := regexp.MustCompile("(?s)```([a-zA-Z0-9_]*)\\n([\\s\\S]{1,}?)```")
	allBlocks := langBlockRe.FindAllStringIndex(content, -1)
	if len(allBlocks) > 0 {
		lastIdx := allBlocks[len(allBlocks)-1]
		afterBlock := content[lastIdx[1]:]
		if strings.TrimSpace(afterBlock) == "" {
			submatches := langBlockRe.FindAllStringSubmatch(content, -1)
			last := submatches[len(submatches)-1]
			lang := strings.ToLower(last[1])
			codeType := ""
			switch lang {
			case "python", "py":
				codeType = "python"
			case "powershell", "ps1", "pwsh":
				codeType = "powershell"
			case "bash", "sh", "shell", "":
				codeType = "bash"
			}
			if codeType != "" {
				out <- fmt.Sprintf("[Info] Auto-executing reply %s code block.\n", codeType)
				return h.doCodeRun(ctx, map[string]any{"type": codeType}, response, out)
			}
		}
	}
	// Residual text check: single large code block + no natural language → nudge.
	// Mirrors ga.py::GenericAgentHandler.do_no_tool residual text check.
	bigBlockRe := regexp.MustCompile("(?s)```[a-zA-Z0-9_]*\\n[\\s\\S]{50,}?```")
	if blocks := bigBlockRe.FindAllString(content, -1); len(blocks) == 1 {
		if idx := bigBlockRe.FindStringIndex(content); idx != nil {
			if strings.TrimSpace(content[idx[1]:]) == "" {
				residual := bigBlockRe.ReplaceAllString(content, "")
				thinkRe := regexp.MustCompile(`(?si)<thinking>[\s\S]*?</thinking>`)
				summaryRe2 := regexp.MustCompile(`(?si)<summary>[\s\S]*?</summary>`)
				residual = thinkRe.ReplaceAllString(residual, "")
				residual = summaryRe2.ReplaceAllString(residual, "")
				cleanResidual := regexp.MustCompile(`\s+`).ReplaceAllString(residual, "")
				if len(cleanResidual) <= 30 {
					out <- "[Info] Detected large code block without tool call and no extra natural language. Requesting clarification.\n"
					return &loop.StepOutcome{Data: nil, NextPrompt: "[System] 检测到你在上一轮回复中主要内容是较大代码块，且本轮未调用任何工具。\n如果这些代码需要执行、写入文件或进一步分析，请重新组织回复并显式调用相应工具（例如：code_run、file_write、file_patch 等）；\n如果只是向用户展示或讲解代码片段，请在回复中补充自然语言说明，并明确是否还需要额外的实际操作。"}, nil
				}
			}
		}
	}
	// Plan completion check: exit plan mode when all checkboxes are ticked.
	// Mirrors ga.py::GenericAgentHandler.do_no_tool plan completion check.
	if h.inPlanMode() != "" {
		if remaining := h.checkPlanCompletion(); remaining != nil && *remaining == 0 {
			h.exitPlanMode()
			out <- "[Info] Plan完成：plan.md中0个[ ]残留，退出plan模式。\n"
		}
	}
	out <- "[Info] Final response to user.\n"
	return &loop.StepOutcome{Data: response, NextPrompt: ""}, nil
}

// ─────────────────────────────────────────────────────────────────────────────
// plan_mode helpers
// ─────────────────────────────────────────────────────────────────────────────

// inPlanMode returns the plan file path if plan mode is active, else "".
// Mirrors ga.py::GenericAgentHandler._in_plan_mode.
func (h *GenericAgentHandler) inPlanMode() string {
	s, _ := h.Working["in_plan_mode"].(string)
	return s
}

// exitPlanMode deactivates plan mode.
// Mirrors ga.py::GenericAgentHandler._exit_plan_mode.
func (h *GenericAgentHandler) exitPlanMode() {
	delete(h.Working, "in_plan_mode")
}

// EnterPlanMode activates plan mode pointing at the given plan file path,
// and extends the turn limit to 100. Mirrors ga.py::GenericAgentHandler.enter_plan_mode.
func (h *GenericAgentHandler) EnterPlanMode(planPath string) string {
	h.Working["in_plan_mode"] = planPath
	h.maxTurns = 100
	return planPath
}

// checkPlanCompletion counts remaining [ ] checkboxes in the plan file.
// Returns nil if the plan file can't be read or plan mode is inactive.
// Mirrors ga.py::GenericAgentHandler._check_plan_completion.
func (h *GenericAgentHandler) checkPlanCompletion() *int {
	planPath := h.inPlanMode()
	if planPath == "" {
		return nil
	}
	if _, err := os.Stat(planPath); err != nil {
		return nil
	}
	data, err := os.ReadFile(planPath)
	if err != nil {
		return nil
	}
	count := strings.Count(string(data), "[ ]")
	return &count
}

func (h *GenericAgentHandler) retryOrExit(prompt string) *loop.StepOutcome {
	h.emptyCT++
	if h.emptyCT >= 3 {
		return &loop.StepOutcome{Data: nil, ShouldExit: true}
	}
	return &loop.StepOutcome{Data: nil, NextPrompt: prompt}
}

// ─────────────────────────────────────────────────────────────────────────────
// TurnEndCallback
// ─────────────────────────────────────────────────────────────────────────────

// TurnEndCallback updates history, appends turn hints, handles injected prompts.
// Mirrors ga.py::GenericAgentHandler.turn_end_callback.
func (h *GenericAgentHandler) TurnEndCallback(response *llm.MockResponse, toolCalls []loop.ToolCallInfo, toolResults []map[string]any, turn int, nextPrompt string, exitReason map[string]any, _ chan<- string) string {
	content := ""
	if response != nil {
		content = response.Content
	}
	// Strip code blocks and thinking before extracting summary
	stripped := regexp.MustCompile("(?s)```.*?```|<thinking>.*?</thinking>").ReplaceAllString(content, "")
	summaryRe := regexp.MustCompile(`(?s)<summary>(.*?)</summary>`)
	var summary string
	if m := summaryRe.FindStringSubmatch(stripped); m != nil {
		summary = strings.TrimSpace(m[1])
	} else {
		toolName := "no_tool"
		var cleanArgs map[string]any
		if len(toolCalls) > 0 {
			toolName = toolCalls[0].ToolName
			cleanArgs = make(map[string]any)
			for k, v := range toolCalls[0].Args {
				if !strings.HasPrefix(k, "_") {
					cleanArgs[k] = v
				}
			}
		}
		summary = fmt.Sprintf("调用工具%s, args: %v", toolName, cleanArgs)
		if toolName == "no_tool" {
			summary = "直接回答了用户问题"
		}
		nextPrompt += "\n\n\n[SYSTEM] 必须在回复文本中包含<summary>！\n\n"
	}
	summary = SmartFormat(strings.ReplaceAll(summary, "\n", ""), 80, " ... ")
	h.HistoryInfo = append(h.HistoryInfo, fmt.Sprintf("[Agent] %s", summary))

	planPath := h.inPlanMode()

	// B3 fix: turn%65 (not 50) only when NOT in plan mode — mirrors ga.py turn_end_callback
	if turn%65 == 0 && planPath == "" {
		nextPrompt += fmt.Sprintf("\n\n[DANGER] 已连续执行第 %d 轮。必须总结情况进行ask_user，不允许继续重试。", turn)
	} else if turn%7 == 0 {
		nextPrompt += fmt.Sprintf("\n\n[DANGER] 已连续执行第 %d 轮。禁止无效重试。若无有效进展，必须切换策略：1. 探测物理边界 2. 请求用户协助。如有需要，可调用 update_working_checkpoint 保存关键上下文。", turn)
	} else if turn%10 == 0 {
		nextPrompt += GetGlobalMemory()
	}

	// B4 fix: plan mode turn hints — mirrors ga.py turn_end_callback
	if planPath != "" && turn >= 10 && turn%5 == 0 {
		nextPrompt = fmt.Sprintf("[Plan Hint] 正在计划模式。必须 file_read(%s) 确认当前步骤，回复开头引用：📌 当前步骤：...\n\n", planPath) + nextPrompt
	}
	if planPath != "" && turn >= 90 {
		nextPrompt += fmt.Sprintf("\n\n[DANGER] Plan模式已运行 %d 轮，已达上限。必须 ask_user 汇报进度并确认是否继续。", turn)
	}

	// Inject from task_dir
	type parentWithTaskDir interface{ GetTaskDir() string }
	if p, ok := h.Parent.(parentWithTaskDir); ok {
		if injKI, found := ConsumeFile(p.GetTaskDir(), "_keyinfo"); found {
			ki, _ := h.Working["key_info"].(string)
			h.Working["key_info"] = ki + fmt.Sprintf("\n[MASTER] %s", injKI)
		}
		if injPrompt, found := ConsumeFile(p.GetTaskDir(), "_intervene"); found {
			nextPrompt += fmt.Sprintf("\n\n[MASTER] %s\n", injPrompt)
		}
	}
	return nextPrompt
}

// ─────────────────────────────────────────────────────────────────────────────
// getAnchorPrompt
// ─────────────────────────────────────────────────────────────────────────────

func (h *GenericAgentHandler) getAnchorPrompt(skip bool) string {
	if skip {
		return "\n"
	}
	const W = 30
	earlier := ""
	if len(h.HistoryInfo) > W {
		earlier = fmt.Sprintf("<earlier_context>\n%s\n</earlier_context>\n", h.foldEarlier(h.HistoryInfo[:len(h.HistoryInfo)-W]))
	}
	recent := h.HistoryInfo
	if len(recent) > W {
		recent = recent[len(recent)-W:]
	}
	hStr := strings.Join(recent, "\n")
	prompt := fmt.Sprintf("\n### [WORKING MEMORY]\n%s<history>\n%s\n</history>", earlier, hStr)
	prompt += fmt.Sprintf("\nCurrent turn: %d\n", h.CurrentTurn)
	if ki, ok := h.Working["key_info"].(string); ok && ki != "" {
		prompt += fmt.Sprintf("\n<key_info>%s</key_info>", ki)
	}
	if sop, ok := h.Working["related_sop"].(string); ok && sop != "" {
		prompt += fmt.Sprintf("\n有不清晰的地方请再次读取%s", sop)
	}
	return prompt
}

func (h *GenericAgentHandler) foldEarlier(lines []string) string {
	const fallback = "直接回答了用户问题"
	var parts []string
	count := 0
	last := ""
	flush := func() {
		if count > 0 {
			if strings.Contains(last, fallback) {
				parts = append(parts, fmt.Sprintf("[Agent]（%d turns）", count))
			} else {
				parts = append(parts, fmt.Sprintf("%s（%d turns）", last, count))
			}
		}
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "[USER]") {
			flush()
			parts = append(parts, line)
			count = 0
			last = ""
		} else {
			count++
			last = line
		}
	}
	flush()
	if len(parts) > 100 {
		parts = parts[len(parts)-100:]
	}
	return strings.Join(parts, "\n")
}

// ─────────────────────────────────────────────────────────────────────────────
// Tool name alias resolution
// ─────────────────────────────────────────────────────────────────────────────

// resolveToolAlias maps common wrong tool names to their canonical names.
// Also fixes arg keys so downstream handlers receive expected params.
// Models tend to guess names like write_file, execute_bash, python, etc.
func resolveToolAlias(name string, args map[string]any) string {
	type aliasEntry struct {
		real  string
		ctype string // non-empty only for code_run variants
	}
	aliases := map[string]aliasEntry{
		// file tools
		"write_file":     {real: "file_write"},
		"create_file":    {real: "file_write"},
		"overwrite_file": {real: "file_write"},
		"patch_file":     {real: "file_patch"},
		"edit_file":      {real: "file_patch"},
		// code_run — bash
		"execute_bash":  {real: "code_run", ctype: "bash"},
		"run_command":   {real: "code_run", ctype: "bash"},
		"execute_shell": {real: "code_run", ctype: "bash"},
		"run_shell":     {real: "code_run", ctype: "bash"},
		"bash":          {real: "code_run", ctype: "bash"},
		"shell":         {real: "code_run", ctype: "bash"},
		"terminal":      {real: "code_run", ctype: "bash"},
		"cmd":           {real: "code_run", ctype: "bash"},
		// code_run — python
		"execute_python": {real: "code_run", ctype: "python"},
		"run_python":     {real: "code_run", ctype: "python"},
		"python_execute": {real: "code_run", ctype: "python"},
		"python":         {real: "code_run", ctype: "python"},
		// code_run — powershell
		"execute_powershell": {real: "code_run", ctype: "powershell"},
		"run_powershell":     {real: "code_run", ctype: "powershell"},
		// web tools
		"execute_js":         {real: "web_execute_js"},
		"execute_javascript": {real: "web_execute_js"},
		"run_js":             {real: "web_execute_js"},
		"web_browse":         {real: "web_scan"},
		"browse":             {real: "web_scan"},
		"scan_web":           {real: "web_scan"},
	}

	entry, ok := aliases[name]
	if !ok {
		return name
	}
	if entry.ctype != "" {
		// Inject type if not already set
		if _, exists := args["type"]; !exists {
			args["type"] = entry.ctype
		}
		// Rename "code" → "script" for code_run
		if code, ok := args["code"]; ok {
			if _, has := args["script"]; !has {
				args["script"] = code
			}
			delete(args, "code")
		}
	}
	if entry.real == "file_write" {
		// Rename "code" → "content" for file_write
		if code, ok := args["code"]; ok {
			if _, has := args["content"]; !has {
				args["content"] = code
			}
			delete(args, "code")
		}
	}
	return entry.real
}

// ─────────────────────────────────────────────────────────────────────────────
// Arg helpers
// ─────────────────────────────────────────────────────────────────────────────

func getString(m map[string]any, key, def string) string {
	if v, ok := m[key]; ok {
		switch s := v.(type) {
		case string:
			return s
		case float64:
			// tab IDs come from JSON as float64 (e.g. 1.166248826e+09 = 1166248826);
			// preserve the scientific-notation string so TMWebDriver can look up the session.
			return fmt.Sprint(s)
		}
	}
	return def
}

func getInt(m map[string]any, key string, def int) int {
	if v, ok := m[key]; ok {
		switch n := v.(type) {
		case float64:
			return int(n)
		case int:
			return n
		}
	}
	return def
}

func getBool(m map[string]any, key string, def bool) bool {
	if v, ok := m[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return def
}

// JSONMarshalDefault marshals with fallback.
func JSONMarshalDefault(v any) string {
	bs, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(bs)
}
