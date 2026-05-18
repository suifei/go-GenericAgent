package agent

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

	"github.com/go-GenericAgent/go-GenericAgent/internal/llm"
	"github.com/go-GenericAgent/go-GenericAgent/internal/loop"
	"github.com/go-GenericAgent/go-GenericAgent/internal/plugins/langfuse"
)

// TaskRequest carries a single user task.
type TaskRequest struct {
	Query  string
	Source string
	Images []string
	Output chan TaskResult
}

// TaskResult carries a streaming or final result chunk.
type TaskResult struct {
	Next   string // streaming chunk (incremental)
	Done   string // full response (task complete)
	Source string
}

// GenericAgent is the main agent orchestrator.
// Mirrors agentmain.py::GenericAgent.
type GenericAgent struct {
	mu          sync.Mutex
	llmClients  []llm.LLMClient
	llmClient   llm.LLMClient
	llmNo       int
	taskQueue   chan TaskRequest
	handler     *GenericAgentHandler
	history     []string
	isRunning   bool
	stopSig     bool
	incOut      bool
	verbose     bool
	peerHint    bool
	taskDir     string
	logPath     string
	toolsSchema []llm.Tool
	tracer      Tracer // optional Langfuse tracer
}

// NewGenericAgent creates and initializes a GenericAgent.
// Mirrors agentmain.py::GenericAgent.__init__.
func NewGenericAgent() *GenericAgent {
	sd := ScriptDir()
	os.MkdirAll(filepath.Join(sd, "temp"), 0o755)

	// Ensure memory files exist
	memDir := filepath.Join(sd, "memory")
	os.MkdirAll(memDir, 0o755)
	memTxt := filepath.Join(memDir, "global_mem.txt")
	if _, err := os.Stat(memTxt); os.IsNotExist(err) {
		os.WriteFile(memTxt, []byte("# [Global Memory - L2]\n"), 0o644)
	}
	memInsight := filepath.Join(memDir, "global_mem_insight.txt")
	if _, err := os.Stat(memInsight); os.IsNotExist(err) {
		suffix := ""
		if os.Getenv("GA_LANG") == "en" {
			suffix = "_en"
		}
		t := filepath.Join(sd, "assets", fmt.Sprintf("global_mem_insight_template%s.txt", suffix))
		if data, err := os.ReadFile(t); err == nil {
			os.WriteFile(memInsight, data, 0o644)
		} else {
			os.WriteFile(memInsight, []byte(""), 0o644)
		}
	}

	ts := time.Now().UnixMicro() % 1000000
	logPath := filepath.Join(sd, "temp", "model_responses", fmt.Sprintf("model_responses_%06d.txt", ts))

	a := &GenericAgent{
		taskQueue: make(chan TaskRequest, 32),
		history:   nil,
		incOut:    false,
		verbose:   true,
		peerHint:  true,
		logPath:   logPath,
	}
	a.loadToolsSchema("")
	a.loadLLMSessions()
	a.initTracer()
	return a
}

// loadToolsSchema loads tools_schema JSON from assets.
// Mirrors agentmain.py::load_tool_schema.
func (a *GenericAgent) loadToolsSchema(suffix string) {
	sd := ScriptDir()
	path := filepath.Join(sd, "assets", fmt.Sprintf("tools_schema%s.json", suffix))
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Printf("[WARN] Cannot load tools schema %s: %v\n", path, err)
		return
	}
	// On non-Windows replace powershell references
	if os.PathSeparator != '\\' {
		data = []byte(strings.ReplaceAll(string(data), "powershell", "bash"))
	}
	var schema []llm.Tool
	if err := jsonUnmarshal(data, &schema); err != nil {
		fmt.Printf("[WARN] Cannot parse tools schema: %v\n", err)
		return
	}
	a.mu.Lock()
	a.toolsSchema = schema
	a.mu.Unlock()
}

// loadLLMSessions (re)loads all LLM clients from mykey config.
// Mirrors agentmain.py::GenericAgent.load_llm_sessions.
func (a *GenericAgent) loadLLMSessions() {
	mk, changed, err := llm.ReloadMykeys()
	if err != nil {
		fmt.Printf("[WARN] Cannot load mykeys: %v\n", err)
		return
	}
	a.mu.Lock()
	hasClients := a.llmClients != nil
	a.mu.Unlock()
	if !changed && hasClients {
		return
	}

	var oldHistory []llm.Message
	a.mu.Lock()
	if a.llmClient != nil {
		oldHistory = a.llmClient.GetBackendHistory()
	}
	a.mu.Unlock()

	var clients []llm.LLMClient
	var mixinPending []struct {
		idx int
		cfg map[string]any
	}

	for k, cfgRaw := range mk {
		if !isLLMKey(k) {
			continue
		}
		cfg, ok := cfgRaw.(map[string]any)
		if !ok {
			continue
		}
		if strings.Contains(k, "mixin") {
			idx := len(clients)
			clients = append(clients, nil) // placeholder
			mixinPending = append(mixinPending, struct {
				idx int
				cfg map[string]any
			}{idx, cfg})
		} else {
			c, err := llm.ResolveClient(k)
			if err == nil && c != nil {
				clients = append(clients, c)
			}
		}
	}

	// Resolve mixin sessions now that all other clients are known
	for _, mp := range mixinPending {
		var sessions []llm.SessionIface
		for _, c := range clients {
			if c == nil {
				continue
			}
			// Extract underlying session from ToolClient / NativeToolClient
			// We need a way to get the SessionIface from LLMClient
			// Use type assertion on the backend
			if getter, ok := c.(interface{ GetBackendSession() llm.SessionIface }); ok {
				sessions = append(sessions, getter.GetBackendSession())
			}
		}
		if len(sessions) > 0 {
			ms, err := llm.NewMixinSession(sessions, mp.cfg)
			if err != nil {
				fmt.Printf("[ERROR] Failed to init MixinSession: %v\n", err)
				continue
			}
			var mixinClient llm.LLMClient
			if ms.IsNative() {
				mixinClient = llm.NewNativeToolClient(ms)
			} else {
				mixinClient = llm.NewToolClient(ms)
			}
			clients[mp.idx] = mixinClient
		}
	}

	// Filter out nils
	var valid []llm.LLMClient
	for _, c := range clients {
		if c != nil {
			valid = append(valid, c)
		}
	}
	if len(valid) == 0 {
		fmt.Printf("[WARN] No LLM clients loaded\n")
		return
	}

	a.mu.Lock()
	a.llmClients = valid
	if a.llmNo >= len(valid) {
		a.llmNo = 0
	}
	a.llmClient = valid[a.llmNo]
	if oldHistory != nil {
		a.llmClient.SetBackendHistory(oldHistory)
	}
	a.mu.Unlock()
}

// isLLMKey returns true if a mykey entry looks like an LLM API config.
func isLLMKey(k string) bool {
	k = strings.ToLower(k)
	for _, kw := range []string{"api", "config", "cookie"} {
		if strings.Contains(k, kw) {
			return true
		}
	}
	return false
}

// GetTaskDir returns the task dir (for interface usage in handler).
func (a *GenericAgent) GetTaskDir() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.taskDir
}

// InjectKeyInfo injects a message into the current handler's key_info.
// Mirrors conductor.py::keyinfo_subagent — visible from next agent turn onward.
func (a *GenericAgent) InjectKeyInfo(msg string) {
	a.mu.Lock()
	h := a.handler
	a.mu.Unlock()
	if h == nil {
		return
	}
	existing, _ := h.Working["key_info"].(string)
	h.Working["key_info"] = existing + fmt.Sprintf("\n[MASTER] %s", msg)
}

// NextLLM switches to the next (or specified) LLM client.
// Mirrors agentmain.py::GenericAgent.next_llm.
func (a *GenericAgent) NextLLM(n int) {
	a.loadLLMSessions()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.llmClients) == 0 {
		return
	}
	if n < 0 {
		a.llmNo = (a.llmNo + 1) % len(a.llmClients)
	} else {
		a.llmNo = n % len(a.llmClients)
	}
	lastC := a.llmClient
	a.llmClient = a.llmClients[a.llmNo]
	if lastC != nil {
		a.llmClient.SetBackendHistory(lastC.GetBackendHistory())
	}
	a.llmClient.SetLastTools("")
	name := strings.ToLower(a.llmClient.GetName())
	if strings.Contains(name, "glm") || strings.Contains(name, "minimax") || strings.Contains(name, "kimi") {
		a.mu.Unlock()
		a.loadToolsSchema("_cn")
		a.mu.Lock()
	} else {
		a.mu.Unlock()
		a.loadToolsSchema("")
		a.mu.Lock()
	}
}

// ListLLMs returns the list of available LLM clients.
func (a *GenericAgent) ListLLMs() []struct {
	Index   int
	Name    string
	Current bool
} {
	a.loadLLMSessions()
	a.mu.Lock()
	defer a.mu.Unlock()
	var result []struct {
		Index   int
		Name    string
		Current bool
	}
	for i, c := range a.llmClients {
		result = append(result, struct {
			Index   int
			Name    string
			Current bool
		}{i, c.GetName(), i == a.llmNo})
	}
	return result
}

// Abort signals the running task to stop.
// Mirrors agentmain.py::GenericAgent.abort.
func (a *GenericAgent) Abort() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.isRunning {
		return
	}
	fmt.Println("Abort current task...")
	a.stopSig = true
	if a.handler != nil {
		// Signal the code stop channel by closing and replacing it
		select {
		case <-a.handler.CodeStop:
			// already closed
		default:
			close(a.handler.CodeStop)
		}
	}
}

// PutTask queues a task and returns a result channel.
// Mirrors agentmain.py::GenericAgent.put_task.
func (a *GenericAgent) PutTask(query, source string, images []string) chan TaskResult {
	out := make(chan TaskResult, 256)
	a.taskQueue <- TaskRequest{Query: query, Source: source, Images: images, Output: out}
	return out
}

// getSystemPrompt builds the system prompt.
// Mirrors agentmain.py::get_system_prompt.
func (a *GenericAgent) getSystemPrompt() string {
	sd := ScriptDir()
	suffix := ""
	if os.Getenv("GA_LANG") == "en" {
		suffix = "_en"
	}
	path := filepath.Join(sd, "assets", fmt.Sprintf("sys_prompt%s.txt", suffix))
	data, err := os.ReadFile(path)
	var prompt string
	if err == nil {
		prompt = string(data)
	}
	prompt += fmt.Sprintf("\nToday: %s\n", time.Now().Format("2006-01-02 Mon"))
	prompt += GetGlobalMemory()
	return prompt
}

// handleSlashCmd processes / commands before normal routing.
// Mirrors agentmain.py::GenericAgent._handle_slash_cmd.
func (a *GenericAgent) handleSlashCmd(rawQuery string, out chan TaskResult) string {
	if !strings.HasPrefix(rawQuery, "/") {
		return rawQuery
	}
	if m := regexp.MustCompile(`^/session\.(\w+)=(.*)`).FindStringSubmatch(strings.TrimSpace(rawQuery)); m != nil {
		k, v := m[1], m[2]
		vfile := filepath.Join(ScriptDir(), "temp", v)
		if data, err := os.ReadFile(vfile); err == nil {
			v = strings.TrimSpace(string(data))
		}
		// Apply attribute to the underlying backend session — mirrors Python setattr(llmclient.backend, k, v)
		a.mu.Lock()
		client := a.llmClient
		a.mu.Unlock()
		if client != nil {
			client.SetBackendAttr(k, v)
		}
		out <- TaskResult{Done: SmartFormat(fmt.Sprintf("✅ session.%s = %v", k, v), 500, " ... "), Source: "system"}
		return ""
	}
	if strings.TrimSpace(rawQuery) == "/resume" {
		return `帮我看看最近有哪些会话可以恢复。读model_responses/目录，按修改时间取最近10个文件，从每个文件里找最后一个<history>...</history>块，用一句话总结每个会话在聊什么，列表给我选。注意读文件后要把字面的\n替换成真换行才能正确匹配。`
	}
	return rawQuery
}

// IsRunning returns true if the agent is currently processing a task.
func (a *GenericAgent) IsRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.isRunning
}

// AppendHistory appends lines to the conversation history.
// SetIncOut controls whether task output is sent as incremental deltas (true)
// or as the full accumulated response on each update (false).
// Mirrors agentmain.py: agent.inc_out = True
func (a *GenericAgent) SetIncOut(v bool) {
	a.mu.Lock()
	a.incOut = v
	a.mu.Unlock()
}

// SetVerbose controls whether the LLM stream is sent verbatim to output (true)
// or only the cleaned final content per turn (false).
// Mirrors agentmain.py: agent.verbose = False
func (a *GenericAgent) SetVerbose(v bool) {
	a.mu.Lock()
	a.verbose = v
	a.mu.Unlock()
}

func (a *GenericAgent) AppendHistory(lines []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.history = append(a.history, lines...)
}

// ClearHistory resets the conversation history and backend history.
func (a *GenericAgent) ClearHistory() {
	a.mu.Lock()
	client := a.llmClient
	a.history = nil
	a.mu.Unlock()
	if client != nil {
		client.SetBackendHistory(nil)
	}
}

// GetLogPath returns the current log path.
func (a *GenericAgent) GetLogPath() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.logPath
}

// GetCurrentLLMClient returns the current LLM client (read-only).
func (a *GenericAgent) GetCurrentLLMClient() llm.LLMClient {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.llmClient
}

// AskSideQuestion performs a one-shot query using current history as context,
// without mutating the agent's conversation history.
// Mirrors btw_cmd.py::_ask.
//
// B8 fix: the previous implementation set backend history to snapCopy+question AND
// also passed the full history+question as chatMsgs, causing Chat/AskNative to
// append the question a second time (double-question sent to API).
// Correct approach: set history to snapCopy (context), pass ONLY the question to Chat.
// Chat/AskNative appends the question once to history, calls API, then defer restores.
func (a *GenericAgent) AskSideQuestion(ctx context.Context, question string, out chan<- string) error {
	a.mu.Lock()
	client := a.llmClient
	a.mu.Unlock()
	if client == nil {
		return fmt.Errorf("no LLM client available")
	}

	// Snapshot current backend history — defer restores it after the call.
	snap := client.GetBackendHistory()
	snapCopy := make([]llm.Message, len(snap))
	copy(snapCopy, snap)

	// Restore to snapshot regardless of success/failure.
	client.SetBackendHistory(snapCopy)
	defer func() {
		client.SetBackendHistory(snapCopy)
	}()

	// Build the side-question wrapper.
	wrapper := question
	if os.Getenv("GA_LANG") != "en" {
		wrapper = "<system-reminder>\n这是用户的临时插问 (side question)。主 agent 仍在后台运行，不会被打断。\n你是独立轻量 sub-agent，基于已有信息一次性作答，无工具可用。\n</system-reminder>\n\n" + question
	} else {
		wrapper = "<system-reminder>\nThis is a side question from the user. The main agent is NOT interrupted.\nYou are a lightweight sub-agent — answer in one shot from existing info, no tools.\n</system-reminder>\n\n" + question
	}

	// Pass ONLY the current question to Chat.
	// For NativeToolClient: backend history (snapCopy) provides context; Chat appends the
	// question once via AskNative → API sees snapCopy+question.
	// For ToolClient: buildProtocolPrompt sees only the question; prior text-prompt history
	// in s.history provides context to the API via AskText.
	chatMsgs := []map[string]any{
		{"role": "user", "content": wrapper},
	}
	_, err := client.Chat(ctx, chatMsgs, nil, out)
	return err
}

// Run is the main task processing loop (runs in its own goroutine).
// Mirrors agentmain.py::GenericAgent.run.
func (a *GenericAgent) Run() {
	for task := range a.taskQueue {
		rawQuery := a.handleSlashCmd(task.Query, task.Output)
		if rawQuery == "" {
			close(task.Output) // prevent monitorDisplayQueue from blocking forever on empty task
			continue
		}

		a.mu.Lock()
		a.isRunning = true
		a.history = append(a.history, fmt.Sprintf("[USER]: %s", SmartFormat(strings.ReplaceAll(rawQuery, "\n", " "), 200, " ... ")))
		client := a.llmClient
		toolsSchema := a.toolsSchema
		verbose := a.verbose
		peerHint := a.peerHint
		logPath := a.logPath
		incOut := a.incOut
		a.mu.Unlock()

		if client == nil {
			fmt.Printf("[Agent] No LLM client available, skipping task (source=%s)\n", task.Source)
			task.Output <- TaskResult{Done: "[Error] No LLM client configured. Please check mykey.json.", Source: task.Source}
			a.mu.Lock()
			a.isRunning = false
			a.mu.Unlock()
			continue
		}

		fmt.Printf("[Agent] Task start (source=%s): %.120s\n", task.Source, strings.ReplaceAll(rawQuery, "\n", " "))

		sysPrompt := a.getSystemPrompt()
		if peerHint {
			sysPrompt += "\n[Peer] 用户提及其他会话/后台任务状态时: temp/model_responses/ (只找近期修改的文件尾部)\n"
		}
		// Add any extra sys prompt from backend
		// (Not easy in Go without type assertion, skipped for now)

		handler := NewGenericAgentHandler(a, append([]string(nil), a.history...), filepath.Join(ScriptDir(), "temp"))
		handler.Tracer = a.tracer
		// Transfer key_info from previous handler
		a.mu.Lock()
		prevHandler := a.handler
		if prevHandler != nil {
			if ki, ok := prevHandler.Working["key_info"].(string); ok && ki != "" {
				ki = regexp.MustCompile(`\n\[SYSTEM\] 此为.*?工作记忆[。\n]*`).ReplaceAllString(ki, "")
				handler.Working["key_info"] = ki
				ps, _ := prevHandler.Working["passed_sessions"].(int)
				handler.Working["passed_sessions"] = ps + 1
				if ps > 0 {
					handler.Working["key_info"] = fmt.Sprintf("%s\n[SYSTEM] 此为 %d 个对话前设置的key_info，若已在新任务，先更新或清除工作记忆。\n", ki, ps)
				}
			}
		}
		a.handler = handler
		a.mu.Unlock()

		client.SetLogPath(logPath)

		// Run the agent loop in a goroutine, collecting chunks
		streamCh := make(chan string, 512)
		var loopErr error
		loopDone := make(chan struct{})
		go func() {
			defer close(loopDone)
			defer close(streamCh) // must close before loopDone so outer for-select can exit
			_, loopErr = loop.AgentRunnerLoop(
				context.Background(),
				client,
				sysPrompt,
				rawQuery,
				handler,
				toolsSchema,
				70,
				verbose,
				nil,
				streamCh,
			)
		}()

		var fullResp strings.Builder
		lastPos := 0
		for {
			select {
			case chunk, ok := <-streamCh:
				if !ok {
					goto loopFinished
				}
				if _, stop := ConsumeFile(a.GetTaskDir(), "_stop"); stop {
					a.Abort()
				}
				a.mu.Lock()
				shouldStop := a.stopSig
				a.mu.Unlock()
				if shouldStop {
					// Drain stream
					for range streamCh {
					}
					goto loopFinished
				}
				fullResp.WriteString(chunk)
				content := fullResp.String()
				if len(content)-lastPos > 50 || strings.Contains(chunk, "LLM Running") {
					var next string
					if incOut {
						next = content[lastPos:]
					} else {
						next = content
					}
					task.Output <- TaskResult{Next: next, Source: task.Source}
					lastPos = len(content)
				}
			}
		}
	loopFinished:
		<-loopDone

		content := fullResp.String()
		if incOut && lastPos < len(content) {
			task.Output <- TaskResult{Next: content[lastPos:], Source: task.Source}
		}
		// Post-process
		if strings.Contains(content, "</summary>") {
			content = strings.ReplaceAll(content, "</summary>", "</summary>\n\n")
		}
		if strings.Contains(content, "</file_content>") {
			fcRe := regexp.MustCompile(`(?s)<file_content>\s*(.*?)\s*</file_content>`)
			content = fcRe.ReplaceAllString(content, "\n````\n<file_content>\n$1\n</file_content>\n````")
		}

		if loopErr != nil {
			content += fmt.Sprintf("\n```\n%s\n```", FormatError(loopErr))
		}
		fmt.Printf("[Agent] Task done (source=%s): response=%d chars, loopErr=%v\n", task.Source, len(content), loopErr)
		task.Output <- TaskResult{Done: content, Source: task.Source}

		a.mu.Lock()
		a.history = handler.HistoryInfo
		a.isRunning = false
		a.stopSig = false
		if a.handler != nil {
			select {
			case <-a.handler.CodeStop:
			default:
				close(a.handler.CodeStop)
			}
		}
		a.mu.Unlock()
	}
}

// initTracer activates the Langfuse tracer if langfuse_config is in mykey.json.
func (a *GenericAgent) initTracer() {
	mk, _, err := llm.ReloadMykeys()
	if err != nil {
		return
	}
	cfg, ok := mk["langfuse_config"].(map[string]any)
	if !ok || cfg == nil {
		return
	}
	c := langfuse.NewFromMap(cfg)
	if c != nil {
		a.tracer = langfuse.NewAgentTracer(c)
	}
}

// jsonUnmarshal decodes JSON.
func jsonUnmarshal(data []byte, v any) error {
	return json.Unmarshal(data, v)
}
