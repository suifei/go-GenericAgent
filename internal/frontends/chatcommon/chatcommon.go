// Package chatcommon provides shared utilities for all chat frontends.
// Mirrors genericagent/frontends/chatapp_common.py.
package chatcommon

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
)

// ─────────────────────────────────────────────────────────────────────────────
// Constants / command lists
// ─────────────────────────────────────────────────────────────────────────────

// HelpCommand is a single slash-command entry.
type HelpCommand struct {
	Cmd  string
	Desc string
}

var HelpCommands = []HelpCommand{
	{"/help", "显示帮助"},
	{"/status", "查看状态"},
	{"/stop", "停止当前任务"},
	{"/new", "开启新对话并清空当前上下文"},
	{"/restore", "恢复上次对话历史"},
	{"/continue", "列出可恢复会话"},
	{"/continue [n]", "恢复第 n 个会话"},
	{"/btw <q>", "side question — 临时插问主 agent 进展，不打断主线"},
	{"/llm", "查看当前模型列表"},
	{"/llm [n]", "切换到第 n 个模型"},
}

var TelegramMenuCommands = []HelpCommand{
	{"help", "显示帮助"},
	{"status", "查看状态"},
	{"stop", "停止当前任务"},
	{"new", "开启新对话并清空当前上下文"},
	{"restore", "恢复上次对话历史"},
	{"continue", "列出可恢复会话；/continue n 恢复第 n 个"},
	{"btw", "临时插问主 agent 进展，不打断主线"},
	{"llm", "查看模型列表；/llm n 切换到指定模型"},
}

func BuildHelpText(commands []HelpCommand) string {
	var sb strings.Builder
	sb.WriteString("📖 命令列表:\n")
	for _, c := range commands {
		sb.WriteString(fmt.Sprintf("%s - %s\n", c.Cmd, c.Desc))
	}
	return strings.TrimRight(sb.String(), "\n")
}

var HelpText = BuildHelpText(HelpCommands)

const FileHint = "If you need to show files to user, use [FILE:filepath] in your response."

// ─────────────────────────────────────────────────────────────────────────────
// Regex patterns
// ─────────────────────────────────────────────────────────────────────────────

var tagPats = func() []*regexp.Regexp {
	tags := []string{"thinking", "summary", "tool_use", "file_content"}
	pats := make([]*regexp.Regexp, len(tags))
	for i, t := range tags {
		pats[i] = regexp.MustCompile(`(?s)<` + t + `>.*?</` + t + `>`)
	}
	return pats
}()

var (
	summaryRe = regexp.MustCompile(`(?s)<summary>\s*(.*?)\s*</summary>`)
	historyRe = regexp.MustCompile(`(?s)<history>\s*(.*?)\s*</history>`)
	// restore log file glob patterns (relative to project root)
	restoreGlobPats = []string{
		"temp/model_responses/model_responses_*.txt",
		"temp/model_responses_*.txt",
	}
)

// ─────────────────────────────────────────────────────────────────────────────
// Text utilities
// ─────────────────────────────────────────────────────────────────────────────

// CleanReply removes internal agent tags and collapses blank lines.
func CleanReply(text string) string {
	for _, re := range tagPats {
		text = re.ReplaceAllString(text, "")
	}
	text = regexp.MustCompile(`\n{3,}`).ReplaceAllString(text, "\n\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return "..."
	}
	return text
}

// ExtractFiles returns all [FILE:path] references in text.
func ExtractFiles(text string) []string {
	return regexp.MustCompile(`\[FILE:([^\]]+)\]`).FindAllString(text, -1)
}

// StripFiles removes [FILE:...] references from text.
func StripFiles(text string) string {
	return strings.TrimSpace(regexp.MustCompile(`\[FILE:[^\]]+\]`).ReplaceAllString(text, ""))
}

// SplitText splits text into chunks of at most limit characters, preferring newline boundaries.
func SplitText(text string, limit int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		text = "..."
	}
	var parts []string
	for len(text) > limit {
		cut := strings.LastIndex(text[:limit], "\n")
		if cut < limit*6/10 {
			cut = limit
		}
		parts = append(parts, strings.TrimRight(text[:cut], " "))
		text = strings.TrimLeft(text[cut:], " \n")
	}
	if text != "" {
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return []string{"..."}
	}
	return parts
}

// BuildDoneText builds a user-visible reply from raw agent output.
func BuildDoneText(rawText string) string {
	files := func() []string {
		var result []string
		for _, f := range ExtractFiles(rawText) {
			// f is "[FILE:path]", extract path
			path := strings.TrimPrefix(strings.TrimSuffix(f, "]"), "[FILE:")
			if _, err := os.Stat(path); err == nil {
				result = append(result, path)
			}
		}
		return result
	}()
	body := StripFiles(CleanReply(rawText))
	if len(files) > 0 {
		if body != "" {
			body += "\n\n"
		}
		for _, p := range files {
			body += "生成文件: " + p + "\n"
		}
		body = strings.TrimRight(body, "\n")
	}
	if body == "" {
		return "..."
	}
	return body
}

// ─────────────────────────────────────────────────────────────────────────────
// Restore (session log recovery)
// ─────────────────────────────────────────────────────────────────────────────

// RestoreInfo holds the result of a successful restore.
type RestoreInfo struct {
	Restored []string
	FileName string
	Count    int
}

func projectRoot() string {
	// project root = executable dir (or go module root heuristic)
	ex, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(ex)
}

func restoreLogFiles() []string {
	root := projectRoot()
	var files []string
	for _, pat := range restoreGlobPats {
		matches, _ := filepath.Glob(filepath.Join(root, pat))
		files = append(files, matches...)
	}
	// deduplicate
	seen := map[string]bool{}
	var unique []string
	for _, f := range files {
		if !seen[f] {
			seen[f] = true
			unique = append(unique, f)
		}
	}
	return unique
}

// restoreBlockHeaderRe matches a block header line (RE2 has no lookahead;
// body extraction is done by position in restoreNativeHistory).
var restoreBlockHeaderRe = regexp.MustCompile(`(?m)^=== (Prompt|Response) ===[ \t]*$`)

func restoreTextPairs(content string) []string {
	users := regexp.MustCompile(`(?s)=== USER ===\n(.+?)(?:=== |$)`).FindAllStringSubmatch(content, -1)
	resps := regexp.MustCompile(`(?s)=== Response ===.*?\n(.+?)(?:=== Prompt|$)`).FindAllStringSubmatch(content, -1)
	var restored []string
	for i := 0; i < len(users) && i < len(resps); i++ {
		u := strings.TrimSpace(users[i][1])
		r := strings.TrimSpace(resps[i][1])
		if len(r) > 500 {
			r = r[:500]
		}
		if u != "" && r != "" {
			restored = append(restored, "[USER]: "+u, "[Agent] "+r)
		}
	}
	return restored
}

func nativePromptObj(body string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &m); err != nil {
		return nil
	}
	if m["role"] != "user" {
		return nil
	}
	if _, ok := m["content"].([]any); !ok {
		return nil
	}
	return m
}

func nativePromptText(prompt map[string]any) string {
	blocks, _ := prompt["content"].([]any)
	var parts []string
	for _, b := range blocks {
		bm, ok := b.(map[string]any)
		if !ok {
			continue
		}
		if bm["type"] == "text" {
			if t, ok := bm["text"].(string); ok && strings.TrimSpace(t) != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func nativeHistoryLines(promptText string) []string {
	m := historyRe.FindStringSubmatch(promptText)
	if m == nil {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(m[1], "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[USER]: ") || strings.HasPrefix(line, "[Agent] ") {
			lines = append(lines, line)
		}
	}
	return lines
}

func nativeFirstUserLine(promptText string) string {
	text := strings.TrimSpace(promptText)
	if text == "" || strings.Contains(text, "<history>") || strings.HasPrefix(text, "### [WORKING MEMORY]") {
		return ""
	}
	if strings.HasPrefix(text, FileHint) {
		text = strings.TrimLeft(text[len(FileHint):], " \t")
	}
	if idx := strings.Index(text, "### 用户当前消息"); idx >= 0 {
		text = strings.TrimSpace(text[idx+len("### 用户当前消息"):])
	}
	return text
}

func nativeResponseSummary(body string) string {
	// Try to find <summary> in response text blocks
	m := summaryRe.FindStringSubmatch(body)
	if m != nil {
		s := strings.TrimSpace(m[1])
		if len(s) > 500 {
			return s[:500]
		}
		return s
	}
	return ""
}

func restoreNativeHistory(content string) []string {
	// RE2 has no lookahead, so find header positions then extract bodies manually.
	idxs := restoreBlockHeaderRe.FindAllStringSubmatchIndex(content, -1)
	if len(idxs) == 0 {
		return nil
	}

	type rawBlock struct{ kind, body string }
	blocks := make([]rawBlock, 0, len(idxs))
	for i, m := range idxs {
		kind := content[m[2]:m[3]]
		bodyStart := m[1]
		if bodyStart < len(content) && content[bodyStart] == '\n' {
			bodyStart++
		}
		var bodyEnd int
		if i+1 < len(idxs) {
			bodyEnd = idxs[i+1][0]
		} else {
			bodyEnd = len(content)
		}
		blocks = append(blocks, rawBlock{kind, content[bodyStart:bodyEnd]})
	}

	type pair struct{ prompt, resp string }
	var pairs []pair
	var pendingPrompt string
	for _, b := range blocks {
		if b.kind == "Prompt" {
			pendingPrompt = b.body
		} else if pendingPrompt != "" {
			pairs = append(pairs, pair{pendingPrompt, b.body})
			pendingPrompt = ""
		}
	}
	// Try reversed pairs
	for i := len(pairs) - 1; i >= 0; i-- {
		p := pairs[i]
		prompt := nativePromptObj(p.prompt)
		if prompt == nil {
			continue
		}
		text := nativePromptText(prompt)
		restored := nativeHistoryLines(text)
		if len(restored) > 0 {
			summary := nativeResponseSummary(p.resp)
			if summary != "" {
				summaryLine := "[Agent] " + summary
				if len(restored) == 0 || restored[len(restored)-1] != summaryLine {
					restored = append(restored, summaryLine)
				}
			}
			return restored
		}
		userText := nativeFirstUserLine(text)
		summary := nativeResponseSummary(p.resp)
		if userText != "" && summary != "" {
			return []string{"[USER]: " + userText, "[Agent] " + summary}
		}
	}
	return nil
}

// FormatRestore loads and parses the most recent session log.
// Returns (info, errMsg). One of them will be non-nil/empty.
func FormatRestore() (*RestoreInfo, string) {
	files := restoreLogFiles()
	if len(files) == 0 {
		return nil, "❌ 没有找到历史记录"
	}
	// find latest by modification time
	var latest string
	var latestTime time.Time
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		if info.ModTime().After(latestTime) {
			latestTime = info.ModTime()
			latest = f
		}
	}
	if latest == "" {
		return nil, "❌ 没有找到历史记录"
	}
	data, err := os.ReadFile(latest)
	if err != nil {
		return nil, "❌ 无法读取历史记录: " + err.Error()
	}
	content := string(data)
	restored := restoreTextPairs(content)
	if len(restored) == 0 {
		restored = restoreNativeHistory(content)
	}
	if len(restored) == 0 {
		return nil, "❌ 历史记录里没有可恢复内容"
	}
	count := 0
	for _, line := range restored {
		if strings.HasPrefix(line, "[USER]: ") {
			count++
		}
	}
	return &RestoreInfo{
		Restored: restored,
		FileName: filepath.Base(latest),
		Count:    count,
	}, ""
}

// ─────────────────────────────────────────────────────────────────────────────
// Runtime checks
// ─────────────────────────────────────────────────────────────────────────────

// EnsureSingleInstance binds a port to ensure only one process runs.
// Returns the listener (keep it open) or calls os.Exit(1) on conflict.
func EnsureSingleInstance(port int, label string) net.Listener {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		fmt.Printf("[%s] Another instance is already running, skipping...\n", label)
		os.Exit(1)
	}
	return ln
}

// RedirectLog redirects stdout/stderr to a log file.
// Note: in Go, proper file-level stdout redirect requires syscall; this writes
// a log marker to the given path instead.
func RedirectLog(scriptFile, logName, label string) {
	logDir := filepath.Join(filepath.Dir(filepath.Dir(scriptFile)), "temp")
	os.MkdirAll(logDir, 0o755)
	logPath := filepath.Join(logDir, logName)
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "[NEW] %s process starting, the above are history infos ...\n", label)
	f.Close()
}

// ─────────────────────────────────────────────────────────────────────────────
// AgentChat — base mixin for chat frontends
// ─────────────────────────────────────────────────────────────────────────────

// AgentChat holds shared state for any chat frontend.
// Mirrors chatapp_common.py::AgentChatMixin.
type AgentChat struct {
	Label         string
	Source        string
	SplitLimit    int
	PingInterval  time.Duration
	Agent         *agent.GenericAgent
	UserTasksDone map[string]bool // chat_id → stop signal
	mu            sync.Mutex
}

// NewAgentChat creates a new AgentChat.
func NewAgentChat(ag *agent.GenericAgent, label, source string) *AgentChat {
	return &AgentChat{
		Label:         label,
		Source:        source,
		SplitLimit:    1500,
		PingInterval:  20 * time.Second,
		Agent:         ag,
		UserTasksDone: make(map[string]bool),
	}
}

// StopTask signals the given chat_id's running task to stop.
func (c *AgentChat) StopTask(chatID string) {
	c.mu.Lock()
	c.UserTasksDone[chatID] = true
	c.mu.Unlock()
}

// HandleCommandText processes a /command and returns a reply string.
// Returns ("", false) if not a command.
func (c *AgentChat) HandleCommandText(chatID, cmd string) (string, bool) {
	parts := strings.Fields(cmd)
	if len(parts) == 0 {
		return "", false
	}
	op := strings.ToLower(parts[0])

	switch op {
	case "/help":
		return HelpText, true
	case "/stop":
		c.StopTask(chatID)
		c.Agent.Abort()
		return "⏹️ 正在停止...", true
	case "/status":
		llms := c.Agent.ListLLMs()
		llmName := "未配置"
		for _, l := range llms {
			if l.Current {
				llmName = fmt.Sprintf("[%d] %s", l.Index, l.Name)
			}
		}
		running := c.Agent.IsRunning()
		status := "🟢 空闲"
		if running {
			status = "🔴 运行中"
		}
		return fmt.Sprintf("状态: %s\nLLM: %s", status, llmName), true
	case "/llm":
		llms := c.Agent.ListLLMs()
		if len(parts) > 1 {
			var n int
			if _, err := fmt.Sscanf(parts[1], "%d", &n); err == nil {
				c.Agent.NextLLM(n)
				for _, l := range c.Agent.ListLLMs() {
					if l.Current {
						return fmt.Sprintf("✅ 已切换到 [%d] %s", l.Index, l.Name), true
					}
				}
			}
			return fmt.Sprintf("用法: /llm <0-%d>", len(llms)-1), true
		}
		var lines []string
		for _, l := range llms {
			marker := "  "
			if l.Current {
				marker = "→ "
			}
			lines = append(lines, fmt.Sprintf("%s[%d] %s", marker, l.Index, l.Name))
		}
		return "LLMs:\n" + strings.Join(lines, "\n"), true
	case "/restore":
		info, err := FormatRestore()
		if err != "" {
			return err, true
		}
		c.Agent.Abort()
		c.Agent.AppendHistory(info.Restored)
		return fmt.Sprintf("✅ 已恢复 %d 轮对话\n来源: %s\n(仅恢复上下文，请输入新问题继续)", info.Count, info.FileName), true
	case "/new":
		c.Agent.Abort()
		c.Agent.ClearHistory()
		return "✅ 已开启新对话，上下文已清空", true
	}
	return "", false
}

// RunAgent sends a task to the agent and streams results.
// sendText is called with each intermediate or final message.
// sendDone is called with the complete final message.
func (c *AgentChat) RunAgent(chatID, text string, sendText func(string), sendDone func(string)) {
	c.mu.Lock()
	c.UserTasksDone[chatID] = false
	c.mu.Unlock()

	sendText("思考中...")
	outCh := c.Agent.PutTask(fmt.Sprintf("%s\n\n%s", FileHint, text), c.Source, nil)

	lastPing := time.Now()
	for result := range outCh {
		c.mu.Lock()
		stopped := c.UserTasksDone[chatID]
		c.mu.Unlock()
		if stopped {
			sendText("⏹️ 已停止")
			return
		}
		if result.Done != "" {
			sendDone(BuildDoneText(result.Done))
			c.mu.Lock()
			delete(c.UserTasksDone, chatID)
			c.mu.Unlock()
			return
		}
		if c.Agent.IsRunning() && time.Since(lastPing) > c.PingInterval {
			sendText("⏳ 还在处理中，请稍等...")
			lastPing = time.Now()
		}
	}
}
