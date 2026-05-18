// Package conductor provides an HTTP + WebSocket server that exposes GenericAgent
// as a REST/WS service and orchestrates multi-agent (subagent) sessions.
// Mirrors genericagent/frontends/conductor.py 1:1.
package conductor

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/go-GenericAgent/go-GenericAgent/internal/agent"
)

// ─────────────────────────────────────────────────────────────────────────────
// Embedded HTML
// ─────────────────────────────────────────────────────────────────────────────

//go:embed conductor.html
var conductorHTML []byte

// ─────────────────────────────────────────────────────────────────────────────
// Config
// ─────────────────────────────────────────────────────────────────────────────

const (
	DefaultHost = "127.0.0.1"
	DefaultPort = 8900
)

// ─────────────────────────────────────────────────────────────────────────────
// Data types
// ─────────────────────────────────────────────────────────────────────────────

// SubAgentState mirrors conductor.py SubAgentState dataclass.
type SubAgentState struct {
	ID        string              `json:"id"`
	Agent     *agent.GenericAgent `json:"-"`
	Prompt    string              `json:"prompt"`
	Reply     string              `json:"reply"`
	Status    string              `json:"status"` // running | stopped | failed | aborted
	CreatedAt float64             `json:"created_at"`
	UpdatedAt float64             `json:"updated_at"`
	LastDone  string              `json:"last_done"`
}

// ChatMessage is a single chat message record.
type ChatMessage struct {
	ID   string `json:"id"`
	Role string `json:"role"`
	Msg  string `json:"msg"`
	Ts   int64  `json:"ts"`
	Read bool   `json:"read"`
}

// ─────────────────────────────────────────────────────────────────────────────
// Server
// ─────────────────────────────────────────────────────────────────────────────

// Server is the Conductor HTTP/WS server.
type Server struct {
	mu               sync.RWMutex
	subagents        map[string]*SubAgentState
	chatMessages     []*ChatMessage
	wsClients        map[*websocket.Conn]bool
	conductorAgent   *agent.GenericAgent
	conductorStarted bool
	conductorEvents  chan map[string]any
	wakeSeq          int64 // monotonically incremented per conductor wake; makes each prompt unique in LLM history
	upgrader         websocket.Upgrader
	host             string
	port             int
}

// New creates a Conductor server.
func New(host string, port int) *Server {
	if host == "" {
		host = DefaultHost
	}
	if port == 0 {
		port = DefaultPort
	}
	s := &Server{
		subagents:       make(map[string]*SubAgentState),
		wsClients:       make(map[*websocket.Conn]bool),
		conductorEvents: make(chan map[string]any, 128),
		host:            host,
		port:            port,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
	return s
}

// Handler builds the HTTP ServeMux and starts the background conductorLoop.
// It is separated from Start so that callers (e.g. integration tests using
// httptest.NewServer) can obtain the handler without binding a real TCP port.
func (s *Server) Handler() http.Handler {
	go s.conductorLoop()

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/readme", s.handleReadme)
	mux.HandleFunc("/subagent", s.handleSubagent)
	mux.HandleFunc("/subagent/", s.handleSubagentByID)
	mux.HandleFunc("/chat", s.handleChat)
	mux.HandleFunc("/ws", s.handleWS)
	return mux
}

// Start starts the HTTP server and background goroutines.
func (s *Server) Start() error {
	mux := s.Handler()
	addr := fmt.Sprintf("%s:%d", s.host, s.port)
	fmt.Printf("[Conductor] Listening on http://%s\n", addr)
	return http.ListenAndServe(addr, mux)
}

// ─────────────────────────────────────────────────────────────────────────────
// HTTP Handlers
// ─────────────────────────────────────────────────────────────────────────────

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Hot-reload: serve conductor.html from the executable's directory if present.
	// Drop a conductor.html next to go-GenericAgent.exe to override without recompiling.
	if exe, err := os.Executable(); err == nil {
		localPath := filepath.Join(filepath.Dir(exe), "conductor.html")
		if data, err := os.ReadFile(localPath); err == nil {
			w.Write(data)
			return
		}
	}
	w.Write(conductorHTML)
}

func (s *Server) handleReadme(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, s.conductorReadme())
}

func (s *Server) handleSubagent(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{"items": s.subagentSnapshot()})
	case http.MethodPost:
		var body struct {
			Prompt string `json:"prompt"`
			Task   string `json:"task"` // alias accepted for backward compat
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		p := body.Prompt
		if p == "" {
			p = body.Task
		}
		if p == "" {
			w.WriteHeader(http.StatusBadRequest)
			writeJSON(w, map[string]any{"error": "prompt (or task) field is required"})
			return
		}
		writeJSON(w, s.startSubagent(p))
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleSubagentByID(w http.ResponseWriter, r *http.Request) {
	sid := strings.TrimPrefix(r.URL.Path, "/subagent/")
	if sid == "" {
		s.handleSubagent(w, r)
		return
	}

	// GET /subagent/{id} — return detailed status for one subagent
	if r.Method == http.MethodGet {
		s.mu.RLock()
		st := s.subagents[sid]
		s.mu.RUnlock()
		if st == nil {
			w.WriteHeader(http.StatusNotFound)
			writeJSON(w, map[string]any{"error": "subagent not found", "id": sid})
			return
		}
		var reply string
		if st.Status == "running" {
			reply = extractLastSummary(st.Reply)
		} else {
			reply = extractLastTextReply(st.Reply)
		}
		writeJSON(w, map[string]any{
			"id":         st.ID,
			"prompt":     st.Prompt,
			"reply":      reply,
			"full_reply": st.Reply,
			"status":     st.Status,
			"created_at": st.CreatedAt,
			"updated_at": st.UpdatedAt,
		})
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Action string `json:"action"`
		Msg    string `json:"msg"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.RLock()
	st := s.subagents[sid]
	s.mu.RUnlock()
	if st == nil {
		w.WriteHeader(http.StatusNotFound)
		writeJSON(w, map[string]any{"error": "subagent not found", "id": sid})
		return
	}

	switch strings.ToLower(strings.TrimSpace(body.Action)) {
	case "keyinfo":
		writeJSON(w, s.keyinfoSubagent(sid, body.Msg))
	case "input", "reply", "append", "message", "msg":
		writeJSON(w, s.inputSubagent(sid, body.Msg))
	case "abort", "kill":
		st.Agent.Abort()
		s.mu.Lock()
		if st2 := s.subagents[sid]; st2 != nil {
			st2.Status = "aborted"
			st2.UpdatedAt = unixNow()
		}
		s.mu.Unlock()
		s.pushCards()
		s.conductorEvents <- map[string]any{"type": "subagent_aborted", "id": sid}
		writeJSON(w, map[string]any{"id": sid, "status": "aborted"})
	default:
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]any{"error": "unknown action: " + body.Action})
	}
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		last := 20
		if v := r.URL.Query().Get("last"); v != "" {
			fmt.Sscanf(v, "%d", &last)
		}
		s.mu.Lock()
		for _, m := range s.chatMessages {
			if m.Role == "user" && !m.Read {
				m.Read = true
			}
		}
		items := s.lastNChat(last)
		s.mu.Unlock()
		s.scheduleBroadcast(map[string]any{"type": "chat_read"})
		writeJSON(w, map[string]any{"items": items})
	case http.MethodPost:
		var body struct {
			Msg  string `json:"msg"`
			Role string `json:"role"`
		}
		body.Role = "conductor"
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		item := s.addChat(body.Msg, body.Role)
		// Mirror conductor.py: POST /chat with role="user" should also wake up the
		// conductor loop (same as a WebSocket user message). This lets HTTP clients
		// (curl, tests, external tools) send user messages without needing WebSocket.
		if body.Role == "user" {
			select {
			case s.conductorEvents <- map[string]any{"type": "user_message", "msg": body.Msg}:
			default: // channel full — conductor will see the unread count on next wake
			}
		}
		writeJSON(w, item)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	// Register connection first, then read state without holding the write lock.
	// Calling subagentSnapshot() (which internally calls s.mu.RLock()) while holding
	// s.mu.Lock() in the same goroutine causes a deadlock in Go's RWMutex.
	s.mu.Lock()
	s.wsClients[conn] = true
	s.mu.Unlock()

	snap := s.subagentSnapshot()
	s.mu.RLock()
	msgs := s.lastNChat(200)
	s.mu.RUnlock()

	// Send hello
	hello, _ := json.Marshal(map[string]any{
		"type":      "hello",
		"subagents": snap,
		"chat":      msgs,
	})
	conn.WriteMessage(websocket.TextMessage, hello)

	defer func() {
		s.mu.Lock()
		delete(s.wsClients, conn)
		s.mu.Unlock()
		conn.Close()
	}()

	for {
		_, msgBytes, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var data map[string]any
		if err := json.Unmarshal(msgBytes, &data); err != nil {
			continue
		}
		msg := strings.TrimSpace(strField(data, "msg"))
		if msg == "" {
			continue
		}
		s.addChat(msg, "user")
		s.conductorEvents <- map[string]any{"type": "user_message", "msg": msg}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Subagent management
// ─────────────────────────────────────────────────────────────────────────────

func (s *Server) startSubagent(prompt string) map[string]any {
	sid := shortID()
	fmt.Printf("[Conductor] Starting subagent %s: %.120s\n", sid, strings.ReplaceAll(prompt, "\n", " "))
	ag := agent.NewGenericAgent()
	ag.SetIncOut(true)   // mirror: agent.inc_out = True
	ag.SetVerbose(false) // mirror: agent.verbose = False

	go ag.Run()

	st := &SubAgentState{
		ID:        sid,
		Agent:     ag,
		Prompt:    prompt,
		Status:    "running",
		CreatedAt: unixNow(),
		UpdatedAt: unixNow(),
	}
	s.mu.Lock()
	s.subagents[sid] = st
	s.mu.Unlock()

	outCh := ag.PutTask(prompt, fmt.Sprintf("subagent:%s", sid), nil)
	go s.monitorDisplayQueue(sid, outCh, true)
	s.pushCards()
	return map[string]any{"id": sid, "status": "running"}
}

func (s *Server) monitorDisplayQueue(agentID string, outCh chan agent.TaskResult, triggerWhenDone bool) {
	var acc strings.Builder
	for result := range outCh {
		if result.Next != "" {
			acc.WriteString(result.Next)
			fmt.Printf("[Subagent:%s] progress +%d bytes (total %d)\n", agentID, len(result.Next), acc.Len())
			s.mu.Lock()
			if st := s.subagents[agentID]; st != nil {
				st.Reply = acc.String()
				st.Status = "running"
				st.UpdatedAt = unixNow()
			}
			s.mu.Unlock()
			s.pushCards()
		}
		if result.Done != "" {
			done := result.Done
			if done == "" {
				done = acc.String()
			}
			fmt.Printf("[Subagent:%s] done, reply=%d chars\n", agentID, len(done))
			s.mu.Lock()
			if st := s.subagents[agentID]; st != nil {
				st.Reply = done
				st.LastDone = done
				if st.Status != "aborted" {
					st.Status = "stopped"
				}
				st.UpdatedAt = unixNow()
			}
			s.mu.Unlock()
			s.pushCards()
			if triggerWhenDone {
				s.conductorEvents <- map[string]any{
					"type":  "subagent_done",
					"id":    agentID,
					"reply": done,
				}
			}
			return
		}
	}
	fmt.Printf("[Subagent:%s] output channel closed (no Done received)\n", agentID)
}

func (s *Server) keyinfoSubagent(sid, msg string) map[string]any {
	s.mu.RLock()
	st := s.subagents[sid]
	s.mu.RUnlock()
	if st == nil {
		return map[string]any{"error": "subagent not found", "id": sid}
	}
	st.Agent.InjectKeyInfo(msg)
	s.mu.Lock()
	if st2 := s.subagents[sid]; st2 != nil {
		st2.UpdatedAt = unixNow()
	}
	s.mu.Unlock()
	return map[string]any{"id": sid, "status": "keyinfo_injected"}
}

func (s *Server) inputSubagent(sid, msg string) map[string]any {
	s.mu.RLock()
	st := s.subagents[sid]
	s.mu.RUnlock()
	if st == nil {
		return map[string]any{"error": "subagent not found", "id": sid}
	}
	if st.Status == "running" {
		return map[string]any{"error": "subagent is still running, cannot input/reply", "id": sid}
	}
	s.mu.Lock()
	st.Prompt = msg
	st.Reply = ""
	st.Status = "running"
	st.UpdatedAt = unixNow()
	s.mu.Unlock()

	outCh := st.Agent.PutTask(msg, fmt.Sprintf("subagent:%s", sid), nil)
	go s.monitorDisplayQueue(sid, outCh, true)
	s.pushCards()
	return map[string]any{"id": sid, "status": "running"}
}

// ─────────────────────────────────────────────────────────────────────────────
// Conductor loop
// ─────────────────────────────────────────────────────────────────────────────

func (s *Server) conductorLoop() {
	s.conductorAgent = agent.NewGenericAgent()
	s.conductorAgent.SetIncOut(true) // mirror: conductor_agent.inc_out = True
	go s.conductorAgent.Run()
	s.mu.Lock()
	s.conductorStarted = true
	s.mu.Unlock()

	for {
		first := <-s.conductorEvents
		time.Sleep(50 * time.Millisecond)
		events := []map[string]any{first}
		for {
			select {
			case ev := <-s.conductorEvents:
				events = append(events, ev)
			default:
				goto done
			}
		}
	done:
		s.wakeSeq++
		prompt := s.conductorPrompt(s.wakeSeq, events)

		// 每轮唤醒前清空 conductor agent 的 LLM 历史。
		// 理由：conductor 是"无状态推理器"——每轮通过 GET /chat 和 GET /subagent
		// 可以完全重建当前状态，跨轮保留 LLM 历史不仅多余，还会导致 token 爆炸
		// (Qwen3.5 32K 上下文，每轮约 3000-6000 token，几轮后即超限)。
		// 原始 Python 设计面向大上下文模型 (Claude/GPT 100K+)，未处理此问题。
		s.conductorAgent.ClearHistory()

		// Snapshot current chat length; any new conductor-role messages added by
		// the agent's own code_run POST /chat calls will increment this.
		s.mu.RLock()
		conductorMsgsBefore := 0
		for _, m := range s.chatMessages {
			if m.Role == "conductor" {
				conductorMsgsBefore++
			}
		}
		s.mu.RUnlock()

		// Plan B: notify frontend that conductor is thinking
		s.scheduleBroadcast(map[string]any{"type": "conductor_thinking", "thinking": true})
		outCh := s.conductorAgent.PutTask(prompt, "conductor", nil)
		// Drain output and capture the final Done text.
		// NOTE: outCh is never closed by the agent; we MUST break on Done,
		// otherwise for...range blocks forever.
		var lastDone string
		for tr := range outCh {
			if tr.Done != "" {
				lastDone = tr.Done
				break
			}
		}
		s.scheduleBroadcast(map[string]any{"type": "conductor_thinking", "thinking": false})
		s.mu.RLock()
		conductorMsgsAfter := 0
		for _, m := range s.chatMessages {
			if m.Role == "conductor" {
				conductorMsgsAfter++
			}
		}
		s.mu.RUnlock()
		fmt.Printf("[ConductorLoop] before=%d after=%d lastDone=%d chars\n", conductorMsgsBefore, conductorMsgsAfter, len(lastDone))
		if conductorMsgsAfter == conductorMsgsBefore && strings.TrimSpace(lastDone) != "" {
			// Model replied but never called POST /chat — store it ourselves.
			// Use extractLastTextReply to strip <think> tags, tool-use XML, and
			// [Status]/[Info] lines, keeping only the clean user-facing final text.
			clean := extractLastTextReply(lastDone)
			if strings.TrimSpace(clean) != "" {
				s.addChat(clean, "conductor")
			}
		}
	}
}

func (s *Server) conductorPrompt(wakeSeq int64, events []map[string]any) string {
	// Mirror: conductor.py::conductor_prompt_from_events — 只传计数，
	// 由 conductor agent 主动调 GET /chat 读取消息正文。
	// wakeSeq 确保每次唤醒在 LLM history 中可区分（避免历史积累导致的模式混淆）。
	s.mu.RLock()
	running, stopped := 0, 0
	for _, st := range s.subagents {
		if st.Status == "running" {
			running++
		} else {
			stopped++
		}
	}
	// conductor.py:277 — 只计数，不读内容；agent 见到 unread>0 应主动 GET /chat
	unread := 0
	// 同时捕获触发本次唤醒的未读消息内容（在 GET /chat 把它们标为 read 之前）。
	// 这与 subagent_done 事件附带 reply 内容的原理相同：conductor 调 GET /chat 时
	// 这些消息已被标为 read=true，LLM 会误以为"已处理"；提前注入内容消除这个歧义。
	var pendingUserMsgs []string
	for _, m := range s.chatMessages {
		if m.Role == "user" && !m.Read {
			unread++
			pendingUserMsgs = append(pendingUserMsgs, m.Msg)
		}
	}
	s.mu.RUnlock()

	// Collect subagent_done reports — include the actual reply so conductor can review it
	var doneSection strings.Builder
	done := 0
	for _, e := range events {
		if e["type"] == "subagent_done" {
			done++
			sid, _ := e["id"].(string)
			reply, _ := e["reply"].(string)
			if sid != "" {
				doneSection.WriteString(fmt.Sprintf("\n[Subagent %s 完成]\n", sid))
				if reply != "" {
					if len(reply) > 3000 {
						reply = reply[:3000] + "\n...(截断)"
					}
					doneSection.WriteString(reply)
					doneSection.WriteString("\n")
				}
			}
		}
	}

	// conductor.py:279 — summary 只放计数，格式与原版一致
	summary := fmt.Sprintf("subagents: %d running, %d stopped | %d条用户未读消息, %d个subagent完成报告",
		running, stopped, unread, done)
	// 把触发本次唤醒的未读消息内容直接注入（在 GET /chat 标为已读之前捕获）。
	// conductor 仍应调 GET /chat 获取完整上下文，此处仅避免 LLM 误判"已处理"。
	if len(pendingUserMsgs) > 0 {
		summary += "\n[本次唤醒的未读消息]"
		for _, m := range pendingUserMsgs {
			summary += fmt.Sprintf("\n- %s", m)
		}
	}
	if doneSection.Len() > 0 {
		summary += doneSection.String()
	}
	base := fmt.Sprintf("http://%s:%d", s.host, s.port)

	return fmt.Sprintf(`你是agent总管。用户只和你对话，你负责一切执行细节。
API: %s

铁律：
- 你绝不亲自执行任何任务，一切工作必须通过POST /subagent分派。你只做调度、审查、沟通。
- 分派完毕后立刻结束本轮回复（停下来）。系统会在下次有事件时自动唤醒你，不需要也不允许轮询等待。
- 禁止：Start-Sleep、反复GET /subagent、任何形式的主动等待循环。
- 每次唤醒只做最小必要动作（发消息/开subagent/reply subagent），做完立刻停（输出纯文字，不再调任何工具）。

停止方式：做完必要操作后，只输出一段纯文字总结（不调任何工具）。loop 会自动结束本轮。

职责：
- 理解用户意图，从记忆和上下文揣摩真实需要，不反复确认显而易见的事
- 涉及改源码、删数据、安全敏感操作，需要改写prompt让subagent先产生方案，然后二次确认执行
- 不准自己探测环境！！！快速转派给subagent以处理用户下一个指令

- 判断用户意图是新任务还是对现有任务的延续，小心分派subagent
- 必要时对subagent追加指令或keyinfo引导
- 有无法确定/无法代劳的事项，列精简checklist一次性问用户（不要一个个问）
- 任务完成后给用户简洁报告

原则：
- 能自己决定的自己决定，只在真正需要用户判断时才打扰
- 验收优先：subagent完成后，先自己审查结果（完成报告已在上面），有问题直接reply让它继续修，反复直到质量过关再报告用户
- POST /chat 是你和用户说话的唯一方式（必须调接口，不要只在回复里写）
- GET /readme 查API用法，GET /chat 看对话历史，GET /subagent 看状态
	- 调API必须使用 code_run 工具（type=python），用XML格式（不要用markdown代码块）：
	  <code_run type="python">import urllib.request; print(urllib.request.urlopen('%s/readme').read().decode())</code_run>
	  <code_run type="python">import urllib.request,json as _j; print(_j.dumps(_j.loads(urllib.request.urlopen('%s/chat?last=20').read()),ensure_ascii=False,indent=2))</code_run>
	  <code_run type="python">import urllib.request,json as _j; urllib.request.urlopen(urllib.request.Request('%s/chat',_j.dumps({'msg':'回复内容'}).encode(),{'Content-Type':'application/json;charset=utf-8'}))</code_run>
	  <code_run type="python">import urllib.request,json as _j; r=_j.loads(urllib.request.urlopen(urllib.request.Request('%s/subagent',_j.dumps({'prompt':'subagent任务描述'}).encode(),{'Content-Type':'application/json;charset=utf-8'})).read()); print(r)</code_run>
- 每次唤醒，**第一步必须**先调 GET /chat?last=20 读取最新对话内容，再决策行动
%s

---
[唤醒 #%d | %s]`, base, base, base, base, base, summary, wakeSeq, time.Now().Format("2006-01-02T15:04:05"))
}

// ─────────────────────────────────────────────────────────────────────────────
// Broadcast & chat helpers
// ─────────────────────────────────────────────────────────────────────────────

func (s *Server) subagentSnapshot() []map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	// Use an allocated (non-nil) slice so JSON encodes as [] not null.
	items := make([]map[string]any, 0, len(s.subagents))
	for _, st := range s.subagents {
		var reply string
		if st.Status == "running" {
			reply = extractLastSummary(st.Reply)
		} else {
			reply = extractLastTextReply(st.Reply)
		}
		items = append(items, map[string]any{
			"id":         st.ID,
			"prompt":     st.Prompt,
			"reply":      reply,
			"status":     st.Status,
			"created_at": st.CreatedAt,
			"updated_at": st.UpdatedAt,
		})
	}
	return items
}

func (s *Server) addChat(msg, role string) *ChatMessage {
	item := &ChatMessage{
		ID:   shortID(),
		Role: role,
		Msg:  msg,
		Ts:   time.Now().UnixMilli(),
		Read: role != "user",
	}
	s.mu.Lock()
	s.chatMessages = append(s.chatMessages, item)
	if len(s.chatMessages) > 200 {
		s.chatMessages = s.chatMessages[len(s.chatMessages)-200:]
	}
	s.mu.Unlock()
	s.scheduleBroadcast(map[string]any{"type": "chat", "item": item})
	return item
}

func (s *Server) lastNChat(n int) []*ChatMessage {
	if n <= 0 || len(s.chatMessages) == 0 {
		return []*ChatMessage{} // return empty slice, not nil, so JSON encodes as []
	}
	if n > len(s.chatMessages) {
		n = len(s.chatMessages)
	}
	return s.chatMessages[len(s.chatMessages)-n:]
}

func (s *Server) pushCards() {
	s.scheduleBroadcast(map[string]any{"type": "subagents", "items": s.subagentSnapshot()})
}

func (s *Server) scheduleBroadcast(payload map[string]any) {
	go s.broadcast(payload)
}

func (s *Server) broadcast(payload map[string]any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var dead []*websocket.Conn
	for conn := range s.wsClients {
		if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
			dead = append(dead, conn)
		}
	}
	for _, conn := range dead {
		delete(s.wsClients, conn)
		conn.Close()
	}
}

func (s *Server) conductorReadme() string {
	base := fmt.Sprintf("http://%s:%d", s.host, s.port)
	lines := []string{
		"Conductor API\tBase: " + base,
		"",
		"POST /chat\tbody: {\"msg\": \"...\"}\t给用户发消息",
		"POST /subagent\tbody: {\"prompt\": \"...\"}\t启动新subagent，返回 {\"id\": \"xxx\"}",
		"POST /subagent/{id}\tbody: {\"action\": \"keyinfo\", \"msg\": \"...\"}\t注入key_info（agent下轮可见）",
		"POST /subagent/{id}\tbody: {\"action\": \"input\", \"msg\": \"...\"}\t开新一轮任务（agent停下后追加）",
		"POST /subagent/{id}\tbody: {\"action\": \"abort\"}\t停止该subagent",
		"GET /chat?last=N\t返回最近N条对话（默认20）",
		"GET /subagent\t返回 {\"items\": [...]}\t查看所有subagent状态（摘要）",
		"GET /subagent/{id}\t返回单个subagent详情，含 full_reply 字段",
		"GET /readme\t本文档",
		"",
		"触发时机: 用户新消息 | subagent done",
	}
	return strings.Join(lines, "\n")
}

// ─────────────────────────────────────────────────────────────────────────────
// Text extraction helpers (mirrors conductor.py)
// ─────────────────────────────────────────────────────────────────────────────

var (
	turnSplitRe = regexp.MustCompile(`\**LLM Running \(Turn \d+\) \.\.\.\**`)
	summaryRe   = regexp.MustCompile(`(?s)<summary>(.*?)</summary>\s*`)
)

func extractLastSummary(full string) string {
	matches := summaryRe.FindAllStringSubmatch(full, -1)
	if len(matches) == 0 {
		return ""
	}
	s := strings.TrimSpace(matches[len(matches)-1][1])
	if len(s) > 1000 {
		return s[len(s)-1000:]
	}
	return s
}

func extractLastTextReply(full string) string {
	parts := turnSplitRe.Split(full, -1)
	last := parts[len(parts)-1]
	last = summaryRe.ReplaceAllString(last, "")
	// Strip <think>...</think> reasoning blocks (Qwen3/DeepSeek style)
	last = regexp.MustCompile(`(?s)<think>.*?</think>\s*`).ReplaceAllString(last, "")
	last = regexp.MustCompile(`\[(Status|Info)\][^\n]*\n?`).ReplaceAllString(last, "")
	// Strip trailing ``` fences left by code_run output markers
	last = regexp.MustCompile("(?m)^`{3,}\\s*$").ReplaceAllString(last, "")
	last = strings.TrimSpace(last)
	if len(last) > 3000 {
		return last[len(last)-3000:]
	}
	return last
}

// ─────────────────────────────────────────────────────────────────────────────
// Utility
// ─────────────────────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, v any) {
	// Must include charset=utf-8; PowerShell 5.1's Invoke-RestMethod uses the
	// system code page (CP936 on Chinese Windows) to decode the response body
	// when Content-Type omits charset, turning UTF-8 bytes into mojibake.
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

func unixNow() float64 {
	return float64(time.Now().UnixMicro()) / 1e6
}

func shortID() string {
	return fmt.Sprintf("%x", time.Now().UnixNano()&0xFFFFFFFF)
}

func strField(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return ""
}

// ─────────────────────────────────────────────────────────────────────────────
// StartDefault is a convenience entry point: start on default host:port.
// ─────────────────────────────────────────────────────────────────────────────

func StartDefault() error {
	return New(DefaultHost, DefaultPort).Start()
}

// Ensure context import is used (for future subagent ctx).
var _ = context.Background

// Ensure io import is used.
var _ = io.EOF
